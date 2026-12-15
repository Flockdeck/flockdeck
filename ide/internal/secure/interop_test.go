//go:build !js

package secure

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestNativeHostAgainstWasm(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	module := filepath.Join(t.TempDir(), "secure.wasm")
	// -x names each step as it starts: a Windows runner once saw the build
	// exit 1 with nothing printed, and this says which step that was.
	build := exec.Command("go", "build", "-x", "-trimpath", "-o", module, "github.com/jmwri/flockdeck/ide/wasm")
	build.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	if out, err := build.CombinedOutput(); err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		t.Fatalf("building the wasm module: %v; the last of its %d lines:\n%s", err, len(lines), strings.Join(lines[max(0, len(lines)-40):], "\n"))
	}
	goroot, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	execJS := filepath.Join(strings.TrimSpace(string(goroot)), "lib", "wasm", "wasm_exec.js")

	f := setup(t)
	f.openLink(time.Minute)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	paired := make(chan PublicKeys, 1)
	roles := make(chan proto.Role, 8)
	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			c, role, err := f.h.Accept(ctx, raw)
			if err != nil {
				continue
			}
			if c.ALPN() == ALPNPair {
				f.list.add(c.Peer(), true, proto.RoleWatch)
				paired <- c.Peer()
			} else {
				roles <- role
			}
			go func() {
				for {
					msg, err := c.Read(ctx)
					if err != nil || c.Write(ctx, msg) != nil {
						return
					}
				}
			}()
		}
	}()

	host := f.host.Public()
	link := f.host.Fingerprint()
	run := exec.CommandContext(ctx, node, "--stack-size=8192", filepath.Join("testdata", "interop.mjs"),
		execJS, module, strconv.Itoa(ln.Addr().(*net.TCPAddr).Port),
		hex.EncodeToString(host.MLDSA), hex.EncodeToString(host.Ed25519), hex.EncodeToString(link[:]))
	var stderr strings.Builder
	run.Stderr = &stderr
	out, err := run.Output()
	if err != nil {
		t.Fatal(err, stderr.String())
	}
	var got struct{ Role, Code, WrongPin, Grant, GrantSig, GrantEd string }
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err, string(out))
	}
	device := <-paired
	code := SafetyCode(host, device)
	if got.Role != string(proto.RoleWatch) || <-roles != proto.RoleWatch {
		t.Error("role", got.Role)
	}
	if got.Code != strings.Join(code[:], " ") {
		t.Error("the two builds show different safety codes:", got.Code)
	}
	fp := device.Fingerprint()
	want := Grant{Host: link, Device: fp, Method: "devices.setRole", Target: fp[:], Role: "owner", Nonce: bytes.Repeat([]byte{6}, 32)}.Message()
	raw := func(s string) []byte { b, _ := hex.DecodeString(s); return b }
	if got.Grant != hex.EncodeToString(want) {
		t.Error("the two builds form different grants")
	}
	if !VerifyGrant(device, want, raw(got.GrantSig), raw(got.GrantEd)) {
		t.Error("the native build does not accept the browser's grant signatures")
	}
	if got.WrongPin != "host_key" {
		t.Error("a wrong pin gave", got.WrongPin)
	}
}
