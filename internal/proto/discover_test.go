package proto

import (
	"context"
	"strings"
	"testing"

	"github.com/ekko-studio/natpilot/internal/netutil"
)

func iface(name, ip, network string) netutil.Iface {
	return netutil.Iface{Name: name, IP: ip, Network: network, Up: true, Family: "ipv4"}
}

func containsCandidate(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// NatPilot on the gateway itself (direct install or host-network Docker on an
// OpenWrt router): the interface's own ".1" IS the PCP/NAT-PMP server. The old
// candidate generator skipped the own address, which made PCP undiscoverable on
// exactly that deployment shape.
func TestCandidateServersIncludesOwnAddress(t *testing.T) {
	ifaces := []netutil.Iface{
		iface("br-lan", "192.168.68.1", "192.168.68.0/24"),
	}
	out := candidateServers("", ifaces)
	if !containsCandidate(out, "192.168.68.1") {
		t.Errorf("candidates = %v, want the router's own .1 included", out)
	}
	if !containsCandidate(out, "192.168.68.254") {
		t.Errorf("candidates = %v, want the subnet .254", out)
	}
}

// A point-to-point /32 link (PPPoE, TUN) has no LAN neighbours: probing the
// ".1"/".254" of its own address would only waste candidate slots.
func TestCandidateServersSkipsPointToPointLinks(t *testing.T) {
	out := candidateServers("1.56.216.1", []netutil.Iface{
		{Name: "pppoe-wan", IP: "1.56.216.231", Network: "1.56.216.231/32", Up: true, Gateway: "1.56.216.1", Family: "ipv4"},
	})
	if len(out) != 1 || out[0] != "1.56.216.1" {
		t.Errorf("candidates = %v, want only the default gateway", out)
	}
}

// PCP carries no IPv4 internal-address field: the gateway maps the requester's
// own address, and THIRD_PARTY is not implemented. A rule for another host must
// be refused so the mapper falls back to IGD instead of silently mapping the
// wrong machine.
func TestPCPRejectsForeignIPv4InternalHost(t *testing.T) {
	c, err := NewPCPClient("127.0.0.1", "192.168.68.1", 0)
	if err != nil {
		t.Fatalf("NewPCPClient: %v", err)
	}
	_, err = c.AddMapping(context.Background(), Mapping{
		Protocol: TCP, InternalHost: "192.168.68.10", InternalPort: 5001,
	})
	if err == nil || !strings.Contains(err.Error(), "192.168.68.10") {
		t.Fatalf("AddMapping(foreign host) = %v, want a refusal naming the host", err)
	}
	// The router's own address is the legitimate PCP case: it must pass the
	// refusal check (it proceeds to the network exchange and fails there
	// against the loopback gateway — any error but the refusal is fine).
	_, err = c.AddMapping(context.Background(), Mapping{
		Protocol: TCP, InternalHost: "192.168.68.1", InternalPort: 5001,
	})
	if err != nil && strings.Contains(err.Error(), "cannot map internal host") {
		t.Errorf("AddMapping(own address) refused: %v", err)
	}
}

// NAT-PMP has the same "source address is the internal address" semantics.
func TestNATPMPRejectsForeignIPv4InternalHost(t *testing.T) {
	c := NewNATPMPClient("127.0.0.1", "192.168.68.1", 0)
	_, err := c.AddMapping(context.Background(), Mapping{
		Protocol: TCP, InternalHost: "192.168.68.10", InternalPort: 5001,
	})
	if err == nil || !strings.Contains(err.Error(), "192.168.68.10") {
		t.Fatalf("AddMapping(foreign host) = %v, want a refusal naming the host", err)
	}
}
