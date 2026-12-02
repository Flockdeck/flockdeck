package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/internal/remote"
	"github.com/jmwri/flockdeck/internal/store"
)

// /remote/trust is how `flockdeck remote verify`, `unverify`, `role` and
// `control` reach a running instance, so that a headless machine, which has no
// window on it, can be set up from its own shell. The change is made by the
// instance, not written to its files behind its back, so it is in force at once,
// is audited, and is told to any window on this machine.
//
// What guards it is the window token, in the URL, on the loopback listener: no
// window reached through the relay has either, and a pane is given the hook
// server's token, which this does not accept. The window token is in the state
// folder, so any program running as this user can read it. The command line
// refuses to run from inside a pane, but that is a check the caller makes about
// itself; docs/remote.md says what it does not stop.

// The operations a TrustRequest names.
const (
	TrustList     = "list"
	TrustVerify   = "verify"
	TrustUnverify = "unverify"
	TrustRole     = "role"
	TrustControl  = "control"
)

// ControlAckText is the wording a person reads before a device may control
// agents, here for the command line to show.
const ControlAckText = controlAckText

// TrustRequest is one operation on one paired device.
type TrustRequest struct {
	Op     string `json:"op"`
	Device string `json:"device,omitempty"`
	// Origin is which of the device's keys verify and unverify are about:
	// "usual" or "desk".
	Origin string `json:"origin,omitempty"`
	Code   string `json:"code,omitempty"`
	Role   string `json:"role,omitempty"`
	Watch  bool   `json:"watch,omitempty"`
	On     bool   `json:"on,omitempty"`
	// Confirmed says the person was shown ControlAckText and agreed to it.
	Confirmed bool `json:"confirmed,omitempty"`
}

// TrustDevice is one paired device as the instance sees it.
type TrustDevice struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Code       string `json:"code,omitempty"`
	DeskCode   string `json:"deskCode,omitempty"`
	Verify     string `json:"verify,omitempty"`
	DeskVerify string `json:"deskVerify,omitempty"`
	Role       string `json:"role"`
	WatchPanes bool   `json:"watchPanes,omitempty"`
	Control    bool   `json:"control,omitempty"`
}

// TrustReply is the answer: what happened, or why nothing did.
type TrustReply struct {
	Message string        `json:"message,omitempty"`
	Error   string        `json:"error,omitempty"`
	Devices []TrustDevice `json:"devices,omitempty"`
}

func (s *Server) handleRemoteTrust(w http.ResponseWriter, r *http.Request) {
	// A browser sends Origin with a POST. Only the command line calls this.
	if !s.authorised(r) || fromRemote(r) || r.Header.Get("Origin") != "" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !requirePost(w, r) || !s.requireURLToken(w, r) {
		return
	}
	var req TrustRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), remoteCallTimeout)
	defer cancel()
	var reply TrustReply
	var err error
	if req.Op == TrustList {
		reply.Devices, _, err = s.trustDevices(ctx)
	} else {
		reply.Message, err = s.trustChange(ctx, req)
	}
	if err != nil {
		reply.Error = err.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(reply)
}

// trustDevices is the paired devices with what each may do. Like the Remote
// dialog's list, it drops what is held for devices that are gone.
func (s *Server) trustDevices(ctx context.Context) ([]TrustDevice, []remote.Device, error) {
	cl, err := s.remoteClient()
	if err != nil {
		return nil, nil, err
	}
	roster, err := cl.Devices(ctx)
	if err != nil {
		return nil, nil, err
	}
	s.forgetVerifiedExcept(roster.Devices)
	s.forgetRolesExcept(roster.Devices)
	s.reconcileApprovals(roster.Devices)
	s.reconcileControl(roster.Devices)
	var selfKey string
	if ra := s.remoteAccess(); ra != nil {
		selfKey = ra.E2EPublicKey()
	}
	out := make([]TrustDevice, len(roster.Devices))
	for i, d := range roster.Devices {
		a := s.deviceAccess(d.ID)
		out[i] = TrustDevice{
			ID: d.ID, Name: d.Name,
			Code:       remoteFingerprint(d.PublicKey, selfKey),
			DeskCode:   remoteFingerprint(d.DeskPublicKey, selfKey),
			Verify:     s.verifyStateFor(d.ID, remote.KeyOriginUsual, d.PublicKey),
			DeskVerify: s.verifyStateFor(d.ID, remote.KeyOriginDesk, d.DeskPublicKey),
			Role:       string(a.EffectiveRole()),
			WatchPanes: a.WatchPanes,
			Control:    a.Control && a.EffectiveRole() == store.RoleFull && !s.controlStale(d, a),
		}
	}
	return out, roster.Devices, nil
}

// trustChange carries out one change, then records it and tells the desk.
func (s *Server) trustChange(ctx context.Context, req TrustRequest) (string, error) {
	// Read before the relay is asked anything: a kill switch thrown while this
	// is being checked wins over turning control on.
	gen := s.controlGen.Load()
	if !validDeviceID(req.Device) {
		return "", errors.New("no device was named")
	}
	// Taking something away works with the relay out of reach; giving needs the
	// relay to still list the device.
	narrowing := req.Op == TrustUnverify || (req.Op == TrustControl && !req.On) ||
		(req.Op == TrustRole && store.Role(req.Role) == store.RoleViewer)
	devices, _, err := s.trustDevices(ctx)
	i := slices.IndexFunc(devices, func(d TrustDevice) bool { return d.ID == req.Device })
	name := ""
	if i >= 0 {
		name = devices[i].Name
	}
	switch {
	case narrowing:
	case err != nil:
		return "", errors.New("could not check that device with the relay, so nothing was changed: " + err.Error())
	case i < 0:
		return "", errors.New("that device is not paired")
	}

	// record writes down and announces a change that took effect. For role and
	// control it runs on the workspace goroutine, where the change is made, so it
	// happens whether or not this request is still being waited for.
	record := func(event, kind, msg string) string {
		if err := s.approvals.audit.writeDurable(auditEvent{Event: event, Device: req.Device, DeviceName: name, Kind: kind}); err != nil {
			s.logLost(err)
			msg += ". This could not be written to the audit log: " + err.Error()
		}
		logf("changed from the command line: %s for device %q", event, req.Device)
		who := tidy(name)
		if who == "" {
			who = req.Device
		}
		s.noticeDesk("Changed from this machine's command line, for "+who+": "+msg, false)
		for _, c := range s.clientList() {
			if !c.remote {
				s.remoteDevices(c)
			}
		}
		return msg
	}

	switch req.Op {
	case TrustVerify, TrustUnverify:
		origin, ok := remote.ParseKeyOrigin(req.Origin)
		if !ok {
			return "", errors.New("no such key")
		}
		v := s.deviceVerifier()
		if v == nil {
			return "", errors.New("verifying a device is not available here")
		}
		if req.Op == TrustVerify {
			switch err := v.VerifyDevice(ctx, req.Device, origin, req.Code); {
			case errors.Is(err, remote.ErrFingerprintMismatch):
				return "", errors.New("that is not the code for this device's key now, so it was not verified. Compare the two codes again")
			case err != nil:
				return "", errors.New("could not verify that device: " + err.Error())
			}
			return record("shell-device-verified", req.Origin, "Device verified"), nil
		}
		err := v.UnverifyDevice(req.Device, origin)
		// The grants that rest on the usual key go whether or not the record
		// could be changed.
		if origin == approveKeyOrigin {
			s.clearApproval(req.Device)
			s.clearControlFor(req.Device, "unverified", "A device's right to control agents was switched off because its verification was removed")
		}
		if err != nil {
			return "", errors.New("could not remove that verification: " + err.Error())
		}
		return record("shell-device-unverified", req.Origin, "Verification removed"), nil

	case TrustRole:
		role := store.Role(req.Role)
		if role != store.RoleFull && role != store.RoleViewer {
			return "", errors.New("a device is either full or a viewer")
		}
		access := store.DeviceAccess{Role: role, WatchPanes: role == store.RoleViewer && req.Watch}
		text, err := s.trustWait(ctx, func(done func(string, bool), applied func()) {
			s.roleApply(req.Device, access, done, applied)
		}, func(text string) string { return record("shell-device-role", req.Role, text) })
		if err == nil && text == "" {
			text = "Nothing to change"
		}
		return text, err

	case TrustControl:
		var keyHash string
		event := "shell-device-control-off"
		if req.On {
			event = "shell-device-control-on"
			if !req.Confirmed {
				return "", errors.New("the wording for Control agents was not agreed to")
			}
			key, ok := s.deviceKey(ctx, req.Device, approveKeyOrigin)
			v := s.deviceVerifier()
			if !ok || v == nil || len(key) == 0 || v.DeviceVerifyState(req.Device, approveKeyOrigin, key) != remote.Verified {
				return "", errors.New("that device's key has not been verified here. Run `flockdeck remote verify` for it first")
			}
			keyHash = store.KeyHash(key)
		} else {
			s.controlGen.Add(1)
		}
		return s.trustWait(ctx, func(done func(string, bool), applied func()) {
			s.controlApply(req.Device, req.On, gen, keyHash, done, applied)
		}, func(text string) string { return record(event, "", text) })

	default:
		return "", errors.New("unknown operation")
	}
}

// trustWait runs a change on the workspace goroutine and waits for its report.
// A report marked as an error is returned as one. run calls applied before done
// if the change took effect; record is then given the report, there and then, so
// a change that was not saved, or whose request has gone, is still recorded.
func (s *Server) trustWait(ctx context.Context, run func(done func(string, bool), applied func()), record func(string) string) (string, error) {
	type outcome struct {
		text  string
		isErr bool
	}
	ch := make(chan outcome, 1)
	took := false
	run(func(text string, isErr bool) {
		if took {
			text = record(text)
		}
		ch <- outcome{text, isErr}
	}, func() { took = true })
	select {
	case o := <-ch:
		if o.isErr {
			return "", errors.New(o.text)
		}
		return o.text, nil
	case <-s.closed:
		return "", errors.New("flockdeck is shutting down")
	case <-ctx.Done():
		return "", errors.New("flockdeck did not answer in time; `flockdeck remote devices` says what is in force")
	}
}

// RequestRemoteTrust asks a running instance to carry out one TrustRequest. A
// refusal comes back as the error.
func RequestRemoteTrust(baseURL, token string, req TrustRequest) (TrustReply, error) {
	var reply TrustReply
	body, err := json.Marshal(req)
	if err != nil {
		return reply, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteCallTimeout+5*time.Second)
	defer cancel()
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/remote/trust?t="+token, bytes.NewReader(body))
	if err != nil {
		return reply, err
	}
	resp, err := http.DefaultClient.Do(hr)
	if err != nil {
		return reply, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return reply, errors.New("the running flockdeck is too old for this command; restart it")
	}
	if resp.StatusCode >= 300 {
		return reply, refused("change what a paired device may do", resp)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&reply); err != nil {
		return reply, err
	}
	if reply.Error != "" {
		return reply, errors.New(strings.TrimSpace(reply.Error))
	}
	return reply, nil
}
