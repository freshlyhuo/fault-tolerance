package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"runtime"

	"fault-tolerance/fault-recovery/pkg/microrepair"
)

func main() {
	log.SetOutput(os.Stdout)
	mainMessage := fmt.Sprintf("startup stage=main: 本修复服务使用 Go 编写; language=Go runtime=%s target=%s/%s", runtime.Version(), runtime.GOOS, runtime.GOARCH)
	log.Print(mainMessage)
	defaultConfig := os.Getenv("FR_MICROSERVICE_CONFIG")
	if defaultConfig == "" {
		defaultConfig = "/etc/repair-services.json"
	}
	path := flag.String("config", defaultConfig, "microservice repair configuration")
	check := flag.Bool("check-config", false, "validate configuration without opening journal or calling services")
	flag.Parse()
	cfg, err := microrepair.LoadConfig(*path)
	if err != nil {
		log.Fatalf("startup stage=config_load: %v", err)
	}
	if *check {
		log.Printf("configuration valid; POWER enabled=%v, THERMAL enabled=%v", cfg.Services["POWER"].Enabled, cfg.Services["THERMAL"].Enabled)
		return
	}
	configMessage := fmt.Sprintf("startup stage=config_loaded: listen=%s authentication_enabled=%v", cfg.Listen, os.Getenv(cfg.PasswordEnv) != "")
	log.Print(configMessage)
	svc, err := microrepair.NewService(cfg, nil)
	if err != nil {
		log.Fatalf("startup stage=journal_init: %v", err)
	}
	defer svc.Close()
	recordStartup := func(message string) {
		if err := svc.RecordStartupLog(message); err != nil {
			log.Fatalf("startup stage=journal_write: %v", err)
		}
	}
	recordStartup(mainMessage)
	recordStartup(configMessage)
	srv, err := svc.NewServer()
	if err != nil {
		log.Fatalf("startup stage=server_init: %v", err)
	}
	listeningMessage := fmt.Sprintf("microservice repair listening on %s; hardware effects require telemetry confirmation", cfg.Listen)
	log.Print(listeningMessage)
	recordStartup(listeningMessage)
	if err := srv.Serve(cfg.Listen); err != nil {
		log.Fatalf("startup stage=server_serve: %v", err)
	}
}
