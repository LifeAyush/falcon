package apiserver

import (
	"log"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/LifeAyush/falcon/apiserver/router"
	"github.com/LifeAyush/falcon/pkg/parsing"
	"github.com/gorilla/mux"
)

func Run() *http.Server {

	muxRouter := mux.NewRouter()
	router.InitRouter(muxRouter)

	core := parsing.GetConfig().Core

	srv := &http.Server{
		Handler:      muxRouter,
		Addr:         net.JoinHostPort(core.ApiHost, strconv.Itoa(core.ApiPort)),
		WriteTimeout: 15 * time.Second,
		ReadTimeout:  15 * time.Second,
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("management api: %v", err)
		}
	}()

	return srv
}
