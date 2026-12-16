package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/LifeAyush/falcon/apiserver"
	_ "github.com/LifeAyush/falcon/pkg/flag"
	"github.com/LifeAyush/falcon/pkg/parsing"
	"github.com/LifeAyush/falcon/pkg/proxy"
)

func main() {

	p := new(proxy.GateServer)
	servers := p.Run()

	log.Printf("Falcon listening on port %d", parsing.GetConfig().Core.Listen)

	apiSrv := apiserver.Run()
	log.Printf("Management API listening on %s", apiSrv.Addr)

	servers = append(servers, apiSrv)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM, syscall.SIGQUIT)
	log.Printf("Received %v, finishing open requests", <-quit)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, s := range servers {
		if err := s.Shutdown(ctx); err != nil {
			log.Printf("Shutdown of %s: %v", s.Addr, err)
		}
	}
	log.Print("Stopped")
}
