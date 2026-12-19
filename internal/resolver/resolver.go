package resolver

import (
	"context"
	"time"

	"github.com/miekg/dns"
)

type Config struct {
	Upstreams  []string
	Timeout    time.Duration
	HedgeDelay time.Duration
}

type UpstreamResolver struct {
	upstreams  []string
	timeout    time.Duration
	hedgeDelay time.Duration
	udpClient  *dns.Client
	tcpClient  *dns.Client
}

func New(cfg Config) *UpstreamResolver {
	if len(cfg.Upstreams) == 0 {
		cfg.Upstreams = []string{"1.1.1.1:53", "8.8.8.8:53"}
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 2 * time.Second
	}
	if cfg.HedgeDelay <= 0 {
		cfg.HedgeDelay = 150 * time.Millisecond
	}
	return &UpstreamResolver{
		upstreams:  append([]string(nil), cfg.Upstreams...),
		timeout:    cfg.Timeout,
		hedgeDelay: cfg.HedgeDelay,
		udpClient:  &dns.Client{},
		tcpClient:  &dns.Client{Net: "tcp"},
	}
}

func (r *UpstreamResolver) dnsQuery(ctx context.Context, addr string, req *dns.Msg) (*dns.Msg, error) {
	resp, _, err := r.udpClient.ExchangeContext(ctx, req, addr)
	if err != nil {
		return nil, err
	}
	if resp.Truncated {
		resp, _, err = r.tcpClient.ExchangeContext(ctx, req, addr)
		if err != nil {
			return nil, err
		}
	}
	return resp, nil
}

func (r *UpstreamResolver) Resolve(ctx context.Context, req *dns.Msg) (*dns.Msg, error) {
	requestCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	var (
		lastResp *dns.Msg
		lastErr  error
	)
	for _, addr := range r.upstreams {
		resp, err := r.dnsQuery(requestCtx, addr, req)
		if err == nil && resp.Rcode != dns.RcodeServerFailure {
			return resp, nil
		}
		lastResp, lastErr = resp, err
	}

	if lastErr != nil {
		return nil, lastErr
	}
	return lastResp, nil
}
