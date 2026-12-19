package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Sanjeevliv/nextdns-mini/internal/resolver"
	"github.com/miekg/dns"
)

func main() {
	upstreams := []string{"1.1.1.1:53", "8.8.8.8:53"}

	if raw := os.Getenv("UPSTREAMS"); raw != "" {
		var parsed []string
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				parsed = append(parsed, trimmed)
			}
		}
		if len(parsed) > 0 {
			upstreams = parsed
		}
	}

	timeout := 2 * time.Second
	if raw := os.Getenv("UPSTREAM_TIMEOUT"); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil {
			timeout = d
		}
	}
	res := resolver.New(resolver.Config{
		Upstreams: upstreams,
		Timeout:   timeout,
	})

	msg := new(dns.Msg)
	msg.SetQuestion("example.com.", dns.TypeA)

	response, err := res.Resolve(context.Background(), msg)
	if err != nil {
		fmt.Println("DNS query failed:", err)
		return
	}
	fmt.Println(response)
}
