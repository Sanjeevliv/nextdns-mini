package resolver

import (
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

func (r *UpstreamResolver) dnsQuery(addr string, req *dns.Msg) (*dns.Msg, error) {
	resp, _, err := r.udpClient.Exchange(req, addr)
	if err != nil {
		return nil, err
	}
	if resp.Truncated {
		resp, _, err = r.tcpClient.Exchange(req, addr)
		if err != nil {
			return nil, err
		}
	}
	return resp, nil
}

func (r *UpstreamResolver) Resolve(req *dns.Msg) (*dns.Msg, error) {
	return r.dnsQuery(r.upstreams[0], req)
}