package controllers

import (
	"encoding/json"
	"log"
	"mime"
	"net/http"

	"github.com/LifeAyush/falcon/apiserver/common"
	"github.com/LifeAyush/falcon/apiserver/resultcodes"
	"github.com/LifeAyush/falcon/pkg/dynamic"
	"github.com/LifeAyush/falcon/pkg/parsing"
)

const maxChangeBody = 64 << 10

type Change struct {
	VarName string `json:"varName"`
	Url     string `json:"url"`
}

// BackendChange points a named backend at a new URL. Requiring a JSON content
// type stops a web page open on the same machine from posting here: browsers
// do not send that type cross-origin without a preflight, which falcon fails.
func BackendChange(w http.ResponseWriter, r *http.Request) {
	if ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || ct != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return
	}

	var change Change
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxChangeBody)).Decode(&change); err != nil {
		fail(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	u, err := parsing.ParseBackendURL(change.Url)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	srv, ok := dynamic.DyServers[change.VarName]
	if !ok {
		fail(w, http.StatusNotFound, "no backend with that varName")
		return
	}

	srv.SetURL(u)
	report(w, http.StatusOK, resultcodes.SUCCESS, "success", true)
}

func fail(w http.ResponseWriter, status int, msg string) {
	report(w, status, resultcodes.ERR, msg, false)
}

func report(w http.ResponseWriter, status, code int, msg string, success bool) {
	if err := common.Report(w, status, code, msg, common.H{"success": success}); err != nil {
		log.Printf("management api: writing reply: %v", err)
	}
}
