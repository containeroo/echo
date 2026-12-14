package profile

import (
	"crypto/subtle"
	"net/http"
	"net/http/pprof"
	"net/url"
	"runtime"
	"strconv"
	"time"

	"github.com/containeroo/echo/test/profile/protocol"
)

// enableSampling activates only the optional runtime sampler needed for this run.
func enableSampling(mode protocol.Mode) {
	switch mode {
	case protocol.Mutex:
		runtime.SetMutexProfileFraction(protocol.MutexFraction)
	case protocol.Block:
		runtime.SetBlockProfileRate(protocol.BlockRate)
	}
}

// Handler exposes one bounded binary profile without the default pprof index or other handlers.
func Handler(mode protocol.Mode, token string) http.Handler {
	mux := http.NewServeMux()
	if !mode.Valid() || len(token) < 32 {
		return mux
	}
	capture := profileHandler(mode)
	mux.HandleFunc("GET /profile", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !validQuery(mode, r) {
			http.Error(w, "invalid profile duration or parameters", http.StatusBadRequest)
			return
		}
		capture.ServeHTTP(w, r)
	})
	return mux
}

// profileHandler selects the standard runtime collector for the requested mode.
func profileHandler(mode protocol.Mode) http.Handler {
	switch mode {
	case protocol.CPU:
		return http.HandlerFunc(pprof.Profile)
	case protocol.Trace:
		return http.HandlerFunc(pprof.Trace)
	default:
		return pprof.Handler(string(mode))
	}
}

// validQuery restricts timed profiles to bounded binary captures and heap to a non-forced snapshot.
func validQuery(mode protocol.Mode, r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	if mode == protocol.Heap {
		return r.URL.RawQuery == ""
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return false
	}
	seconds, err := strconv.Atoi(query.Get("seconds"))
	if err != nil || seconds < 1 || seconds > int(protocol.MaxDuration/time.Second) {
		return false
	}
	return len(query) == 1 && len(query["seconds"]) == 1 && mode.ValidDuration(time.Duration(seconds)*time.Second)
}
