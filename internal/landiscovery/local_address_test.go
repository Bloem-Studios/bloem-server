package landiscovery

import (
	"net"
	"testing"

	"github.com/miekg/dns"
)

// A response stuffed with address records for our host name must cost one
// interface listing, not one per record: the records arrive unauthenticated
// from anyone on the link.
func TestConflictsListsLocalAddressesOncePerMessage(t *testing.T) {
	svc := service{instance: "Silo", host: "silo-test", port: 8096}
	msg := new(dns.Msg)
	msg.Response = true
	for i := 0; i < 500; i++ {
		msg.Answer = append(msg.Answer, &dns.A{
			Hdr: dns.RR_Header{Name: svc.hostName(), Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 120},
			A:   net.IPv4(192, 0, 2, 10),
		})
	}
	listings := 0
	list := func() ([]net.Addr, error) {
		listings++
		return []net.Addr{&net.IPNet{IP: net.IPv4(192, 0, 2, 10), Mask: net.CIDRMask(24, 32)}}, nil
	}

	_, host := svc.conflicts(msg, localAddressChecker(list))
	if host {
		t.Fatal("our own address reported as a host-name conflict")
	}
	if listings != 1 {
		t.Fatalf("listed local addresses %d times for one message, want 1", listings)
	}

	msg.Answer = append(msg.Answer, &dns.A{
		Hdr: dns.RR_Header{Name: svc.hostName(), Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 120},
		A:   net.IPv4(198, 51, 100, 7),
	})
	listings = 0
	if _, host := svc.conflicts(msg, localAddressChecker(list)); !host {
		t.Fatal("another host's address for our name was not reported as a conflict")
	}
	if listings != 1 {
		t.Fatalf("listed local addresses %d times for one message, want 1", listings)
	}
}
