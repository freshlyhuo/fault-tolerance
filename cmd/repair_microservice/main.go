package main

import (
	"flag"
	"log"
	"os"

	"fault-tolerance/fault-recovery/pkg/microrepair"
)

func main() {
	defaultConfig := os.Getenv("FR_MICROSERVICE_CONFIG")
	if defaultConfig == "" {
		defaultConfig = "/etc/repair-services.json"
	}
	path := flag.String("config", defaultConfig, "microservice repair configuration")
	check := flag.Bool("check-config", false, "validate configuration without opening journal or calling services")
	flag.Parse()
	cfg, err := microrepair.LoadConfig(*path)
	if err != nil {
		log.Fatal(err)
	}
	if *check {
		log.Printf("configuration valid; POWER enabled=%v, THERMAL enabled=%v", cfg.Services["POWER"].Enabled, cfg.Services["THERMAL"].Enabled)
		return
	}
	svc, err := microrepair.NewService(cfg, nil)
	if err != nil {
		log.Fatal(err)
	}
	defer svc.Close()
	srv, err := svc.NewServer()
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("microservice repair listening on %s; hardware effects require telemetry confirmation", cfg.Listen)
	if err := srv.Serve(cfg.Listen); err != nil {
		log.Fatal(err)
	}
}
