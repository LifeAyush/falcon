package main

import (
	"context"
	"fmt"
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

	//wait exit
	quit := make(chan os.Signal)
	signal.Notify(quit, syscall.SIGKILL, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM, syscall.SIGQUIT)
	sig := <-quit
	fmt.Println("Start shutdown Server ...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, s := range servers {
		if err := s.Shutdown(ctx); err != nil {
			fmt.Printf("Server Shutdown error, signal:%v error:%s\n", sig, err)
		}
	}

	fmt.Printf("Safe exit server, signal:%v\n", sig)
}
