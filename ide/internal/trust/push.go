package trust

import (
	"slices"

	"github.com/jmwri/flockdeck/ide/proto"
)

// PushSub is a device's push subscription. The endpoint is a capability: who
// holds it can have the browser shown the notification.
type PushSub struct {
	Endpoint string          `json:"endpoint"`
	Kinds    proto.PushKinds `json:"kinds"`
}

// PushDevice is a verified device with a subscription.
type PushDevice struct {
	ID, Name string
	Sub      PushSub
}

// SetPush stores a verified device's subscription, or with nil removes it.
// A browser has one subscription, so the same endpoint under another device
// (an earlier pairing of this browser) is dropped.
func (s *Store) SetPush(id string, sub *PushSub) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.usableLocked(); err != nil {
		return err
	}
	d := s.findLocked(id)
	if d == nil || !d.verified() {
		return ErrNoDevice
	}
	if sub != nil {
		for _, other := range s.data.Devices {
			if other != d && other.Push != nil && other.Push.Endpoint == sub.Endpoint {
				other.Push = nil
			}
		}
		c := *sub
		sub = &c
	}
	d.Push = sub
	return s.saveLocked()
}

// PushDevices are the devices to notify, oldest first.
func (s *Store) PushDevices() []PushDevice {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PushDevice
	for _, d := range s.data.Devices {
		if d.Push != nil && d.verified() {
			out = append(out, PushDevice{ID: d.ID, Name: d.Name, Sub: *d.Push})
		}
	}
	return slices.Clip(out)
}

// IsOwner reports whether a device is a verified Owner.
func (s *Store) IsOwner(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isOwnerLocked(id)
}
