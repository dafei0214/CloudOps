// cloudops-agent: runs on every managed server (Linux / Windows).
//
//	cloudops-agent register --server https://ops.example.com --token <code>
//	cloudops-agent install     # install as systemd unit / Windows service and start
//	cloudops-agent run         # run in foreground (what the service executes)
//	cloudops-agent uninstall
//	cloudops-agent version
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/cloudops/cloudops/internal/agent"
	"github.com/cloudops/cloudops/internal/proto"
)

func usage() {
	fmt.Fprintf(os.Stderr, `CloudOps agent %s

Usage:
  cloudops-agent register --server URL --token CODE   register this host
  cloudops-agent install                              install & start as a system service
  cloudops-agent run                                  run in the foreground
  cloudops-agent uninstall                            stop & remove the service
  cloudops-agent version
`, proto.Version)
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("[cloudops-agent] ")
	if len(os.Args) < 2 {
		// started by the Windows SCM without args falls through to run
		if ok, _ := agent.RunService(runLoop); ok {
			return
		}
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "register":
		fs := flag.NewFlagSet("register", flag.ExitOnError)
		server := fs.String("server", "", "platform URL, e.g. https://ops.example.com")
		token := fs.String("token", "", "one-time enroll token")
		_ = fs.Parse(os.Args[2:])
		if *server == "" || *token == "" {
			usage()
			os.Exit(2)
		}
		if err := agent.Register(*server, *token); err != nil {
			log.Fatal(err)
		}
	case "install":
		if err := agent.Install(); err != nil {
			log.Fatal(err)
		}
		fmt.Println("service installed and started")
	case "uninstall":
		if err := agent.Uninstall(); err != nil {
			log.Fatal(err)
		}
		fmt.Println("service removed")
	case "run":
		if ok, err := agent.RunService(runLoop); ok {
			if err != nil {
				log.Fatal(err)
			}
			return
		}
		stop := make(chan struct{})
		go func() {
			c := make(chan os.Signal, 1)
			signal.Notify(c, os.Interrupt, syscall.SIGTERM)
			<-c
			close(stop)
		}()
		runLoop(stop)
	case "desktop": // internal: helper launched in the user session (Windows)
		fs := flag.NewFlagSet("desktop", flag.ExitOnError)
		relay := fs.String("relay", "", "")
		session := fs.String("session", "", "")
		_ = fs.Parse(os.Args[2:])
		if err := agent.RunDesktopHelper(*relay, *session); err != nil {
			log.Fatal(err)
		}
	case "version":
		fmt.Println(proto.Version)
	default:
		usage()
		os.Exit(2)
	}
}

func runLoop(stop <-chan struct{}) {
	cfg, err := agent.LoadConfig()
	if err != nil {
		log.Fatalf("load config %s: %v", agent.ConfigPath(), err)
	}
	agent.CleanupOldBinary() // left behind by a Windows self-upgrade
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-stop; cancel() }()
	agent.Run(ctx, cfg)
}
