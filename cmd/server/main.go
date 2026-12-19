package main

import (
	"fmt"

	"github.com/miekg/dns"
)

func main() {
	msg := new(dns.Msg)
	msg.SetQuestion("example.com.", dns.TypeA)

	// client := new(dns.Client)
	response, err := dnsQuery("1.1.1.1:53", msg)
	if err != nil {
		fmt.Println("DNS query failed:", err)
		return
	}
	fmt.Println(response)
}

func dnsQuery(addr string, req *dns.Msg) (*dns.Msg, error) {
	udpClient := new(dns.Client)
	resp, _, err := udpClient.Exchange(req, addr)
	if err != nil {
		return nil, err
	}
	if resp.Truncated {
		tcpClient := &dns.Client{Net: "tcp"}
		tcpResp, _, err := tcpClient.Exchange(req, addr)
		if err != nil {
			return nil, err
		}
		return tcpResp, nil
	}
	return resp, nil
}
