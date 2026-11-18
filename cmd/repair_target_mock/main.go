package main

import (
	"flag"
	"log"
	"os"

	"fault-tolerance/fault-recovery/pkg/repairtest"
)

func main() {
	addr := flag.String("addr", "0.0.0.0:4553", "test target VSOA listen address")
	flag.Parse()
	srv, err := repairtest.NewMock().NewServer(os.Getenv("MOCK_VSOA_PASSWORD"))
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("%s listening on %s (synthetic state only)", repairtest.MockIdentity, *addr)
	if err := srv.Serve(*addr); err != nil {
		log.Fatal(err)
	}
}
