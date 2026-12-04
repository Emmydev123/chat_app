package main

import (
	"bufio"
	"flag"
	"log"
	"net"
)

func main() {
	udpPort := flag.String("udp", "9000", "UDP port")
	tcpPort := flag.String("tcp", "9001", "TCP port")
	flag.Parse()

	go serveUDP(":" + *udpPort)
	serveTCP(":" + *tcpPort)
}

func serveUDP(addr string) {
	conn, err := net.ListenPacket("udp", addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("UDP server listening on %s", addr)

	buf := make([]byte, 1024)
	for {
		n, remote, err := conn.ReadFrom(buf)
		if err == nil {
			_, _ = conn.WriteTo(buf[:n], remote)
		}
	}
}

func serveTCP(addr string) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("TCP server listening on %s", addr)

	for {
		conn, err := ln.Accept()
		if err != nil {
			continue
		}
		go func(c net.Conn) {
			defer c.Close()
			sc := bufio.NewScanner(c)
			for sc.Scan() {
				_, _ = c.Write(append(sc.Bytes(), '\n'))
			}
		}(conn)
	}
}
