package resolver

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func startFakeDNS(t *testing.T, handler dns.HandlerFunc) string {
	t.Helper()

	lsn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	addr := lsn.Addr().String()

	pkt, err := net.ListenPacket("udp", addr)
	if err != nil {
		_ = lsn.Close()
		t.Fatalf("listen udp: %v", err)
	}

	tcpReady := make(chan struct{})
	udpReady := make(chan struct{})

	tcpSrv := &dns.Server{
		Listener:          lsn,
		Handler:           handler,
		NotifyStartedFunc: func() { close(tcpReady) },
	}
	udpSrv := &dns.Server{
		PacketConn:        pkt,
		Handler:           handler,
		NotifyStartedFunc: func() { close(udpReady) },
	}

	go func() { _ = tcpSrv.ActivateAndServe() }()
	go func() { _ = udpSrv.ActivateAndServe() }()

	<-tcpReady
	<-udpReady

	t.Cleanup(func() {
		_ = tcpSrv.Shutdown()
		_ = udpSrv.Shutdown()
	})

	return addr
}

func TestResolveUDP(t *testing.T) {
	addr := startFakeDNS(t, func(w dns.ResponseWriter, r *dns.Msg) {
		resp := new(dns.Msg)
		resp.SetReply(r)
		rr, _ := dns.NewRR("example.com. 60 IN A 93.184.216.34")
		resp.Answer = []dns.RR{rr}
		_ = w.WriteMsg(resp)
	})

	res := New(Config{Upstreams: []string{addr}})

	req := new(dns.Msg)
	req.SetQuestion("example.com.", dns.TypeA)

	resp, err := res.Resolve(context.Background(), req)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if resp.Rcode != dns.RcodeSuccess {
		t.Fatalf("got rcode %s, want NOERROR", dns.RcodeToString[resp.Rcode])
	}
	if len(resp.Answer) != 1 {
		t.Fatalf("got %d answers, want 1", len(resp.Answer))
	}

	got := resp.Answer[0].(*dns.A).A.String()
	if got != "93.184.216.34" {
		t.Fatalf("got IP %s, want 93.184.216.34", got)
	}
}

func TestResolveTCPFallback(t *testing.T) {
	var usedTCP atomic.Bool
	addr := startFakeDNS(t, func(w dns.ResponseWriter, r *dns.Msg) {
		resp := new(dns.Msg)
		resp.SetReply(r)
		if w.LocalAddr().Network() == "udp" {
			resp.Truncated = true
			_ = w.WriteMsg(resp)
			return
		}
		usedTCP.Store(true)
		_ = w.WriteMsg(resp)
	})

	res := New(Config{Upstreams: []string{addr}})

	req := new(dns.Msg)
	req.SetQuestion("example.com.", dns.TypeA)

	resp, err := res.Resolve(context.Background(), req)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if !usedTCP.Load() {
		t.Fatal("expected TCP fallback to be called")
	}
	if resp.Truncated {
		t.Fatal("expected non-truncated TCP response")
	}
}

func TestResolveFailover(t *testing.T) {
	tests := []struct {
		name          string
		primaryRcode  int
		wantRcode     int
		wantSecondary bool
	}{
		{
			name:          "fails over on SERVFAIL",
			primaryRcode:  dns.RcodeServerFailure,
			wantRcode:     dns.RcodeSuccess,
			wantSecondary: true,
		},
		{
			name:          "does not retry NXDOMAIN",
			primaryRcode:  dns.RcodeNameError,
			wantRcode:     dns.RcodeNameError,
			wantSecondary: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var secondaryCalled atomic.Bool

			primary := startFakeDNS(t, func(w dns.ResponseWriter, r *dns.Msg) {
				resp := new(dns.Msg)
				resp.SetRcode(r, tc.primaryRcode)
				_ = w.WriteMsg(resp)
			})
			secondary := startFakeDNS(t, func(w dns.ResponseWriter, r *dns.Msg) {
				secondaryCalled.Store(true)
				resp := new(dns.Msg)
				resp.SetReply(r)
				_ = w.WriteMsg(resp)
			})

			res := New(Config{Upstreams: []string{primary, secondary}})

			req := new(dns.Msg)
			req.SetQuestion("example.com.", dns.TypeA)

			resp, err := res.Resolve(context.Background(), req)
			if err != nil {
				t.Fatalf("Resolve failed: %v", err)
			}
			if resp.Rcode != tc.wantRcode {
				t.Fatalf("got rcode %s, want %s", dns.RcodeToString[resp.Rcode], dns.RcodeToString[tc.wantRcode])
			}
			if secondaryCalled.Load() != tc.wantSecondary {
				t.Fatalf("secondaryCalled=%v, want %v", secondaryCalled.Load(), tc.wantSecondary)
			}
		})
	}
}

func TestResolveTimeout(t *testing.T) {
	done := make(chan struct{})
	defer close(done)

	addr := startFakeDNS(t, func(w dns.ResponseWriter, r *dns.Msg) {
		<-done
	})

	res := New(Config{
		Upstreams: []string{addr},
		Timeout:   50 * time.Millisecond,
	})

	req := new(dns.Msg)
	req.SetQuestion("slow.example.", dns.TypeA)

	_, err := res.Resolve(context.Background(), req)
	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
}
