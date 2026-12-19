package main

import (
	"fmt"

	"github.com/miekg/dns"
	"github.com/sanjeevliv/nextdns-mini/internal/resolver"
)

func main() {
	res := resolver.New(resolver.Config{})

	msg := new(dns.Msg)
	msg.SetQuestion("example.com.", dns.TypeA)

	response, err := res.Resolve(msg)
	if err != nil {
		fmt.Println("DNS query failed:", err)
		return
	}
	fmt.Println(response)
}

// func dnsQuery(addr string, req *dns.Msg) (*dns.Msg, error) {
// 	udpClient := new(dns.Client)
// 	resp, _, err := udpClient.Exchange(req, addr)
// 	if err != nil {
// 		return nil, err
// 	}
// 	if resp.Truncated {
// 		println("UDP query truncated, trying over TCP...")
// 		tcpClient := &dns.Client{Net: "tcp"}
// 		tcpResp, _, err := tcpClient.Exchange(req, addr)
// 		if err != nil {
// 			return nil, err
// 		}
// 		return tcpResp, nil
// 	}
// 	return resp, nil
// }
