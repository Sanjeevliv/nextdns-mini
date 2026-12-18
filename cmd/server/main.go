package main

import (
	"fmt"

	"github.com/miekg/dns"
)

func main() {
	msg := new(dns.Msg)
	msg.SetQuestion("example.com.", dns.TypeA)
	client := new(dns.Client)
	response, _, err := client.Exchange(msg, "1.1.1.1:53")
	if err != nil {
		fmt.Println("DNS query failed:", err)
		return
	}
	// fmt.Printf("Rcode: %d\n", response.Rcode)

	// switch response.Rcode {
	// case dns.RcodeSuccess:
	// 	fmt.Println("Status: NOERROR")
	// case dns.RcodeNameError:
	// 	fmt.Println("Status: NXDOMAIN")
	// case dns.RcodeServerFailure:
	// 	fmt.Println("Status: SERVFAIL")
	// }

	// for _, rr := range response.Answer {
	// 	fmt.Println("Answer:", rr)
	// 	fmt.Println("TTL:", rr.Header().Ttl, "seconds")
	// }
	fmt.Println(response)

}
