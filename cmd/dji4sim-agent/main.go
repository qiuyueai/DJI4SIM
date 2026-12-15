package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"dji4sim/internal/cloud"
)

func main() {
	configPath := flag.String("config", "", "agent config file")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(cloud.Version)
		return
	}
	if *configPath == "" {
		fmt.Fprintln(os.Stderr, "Usage: dji4sim-agent -config <agent.json>")
		os.Exit(2)
	}
	config, err := cloud.LoadAgentConfig(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	logFile, err := cloud.SetupLogger(config.LogFile, "[agent] ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	if logFile != nil {
		defer logFile.Close()
	}
	agent, err := cloud.NewAgent(config, log.Default())
	if err != nil {
		log.Printf("configuration error: %v", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("DJI4SIM Cloud agent %s starting", cloud.Version)
	if err := agent.Run(ctx); err != nil {
		log.Printf("agent stopped: %v", err)
		os.Exit(1)
	}
}
