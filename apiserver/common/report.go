package common

import (
	"encoding/json"
	"net/http"
)

// Report writes a JSON reply with the given HTTP status.
func Report(w http.ResponseWriter, status, code int, msg string, body interface{}) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(map[string]interface{}{"code": code, "msg": msg, "body": body})
}
