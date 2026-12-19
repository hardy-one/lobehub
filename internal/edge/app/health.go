package app

import (
	"net/http"
	"strconv"
)

var (
	healthOKBody              = []byte("{\"status\":\"ok\"}\n")
	healthMethodNotAllowedMsg = []byte("{\"error\":\"method not allowed\"}\n")
)

// healthHandler serves the built-in liveness endpoint. Only GET is accepted;
// every other method (including HEAD and OPTIONS) receives 405 with
// Allow: GET. The response is fixed JSON so field order is stable and no
// request data or environment details leak into it.
type healthHandler struct{}

func (healthHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeFixedJSON(w, http.StatusMethodNotAllowed, healthMethodNotAllowedMsg)
		return
	}
	writeFixedJSON(w, http.StatusOK, healthOKBody)
}

func writeFixedJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
