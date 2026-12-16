// Package server serves the private, bounded runtime profiling endpoint.
package server

import (
	"crypto/subtle"
	"net/http"
	"net/http/pprof"
	"net/url"
	"strconv"
	"time"

	"github.com/containeroo/echo/test/internal/profile/protocol"
)

// Handler exposes one bounded binary profile without the default pprof index or other handlers.
func Handler(mode protocol.Mode, token string) http.Handler {
	mux := http.NewServeMux()
	if !mode.Valid() || len(token) < 32 {
		return mux
	}

	mux.Handle("GET /profile", profileEndpoint(mode, token))

	return mux
}

// profileEndpoint constructs an authenticated handler for the selected profile mode.
func profileEndpoint(mode protocol.Mode, token string) http.Handler {
	capture := profileHandler(mode)
	validate := queryValidator(mode)
	authorization := []byte("Bearer " + token)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), authorization) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		if r.Method != http.MethodGet || !validate(r.URL.RawQuery) {
			http.Error(w, "invalid profile duration or parameters", http.StatusBadRequest)
			return
		}

		capture.ServeHTTP(w, r)
	})
}

// profileHandler selects the standard runtime collector for the requested mode.
func profileHandler(mode protocol.Mode) http.Handler {
	switch mode {
	case protocol.ModeCPU:
		return http.HandlerFunc(pprof.Profile)
	case protocol.ModeTrace:
		return http.HandlerFunc(pprof.Trace)
	default:
		return pprof.Handler(string(mode))
	}
}

// queryValidator selects the query validation rules for the configured profile mode.
func queryValidator(mode protocol.Mode) func(string) bool {
	if mode == protocol.ModeHeap {
		return func(rawQuery string) bool {
			return rawQuery == ""
		}
	}

	maxSeconds := int(mode.DurationLimit() / time.Second)

	return func(rawQuery string) bool {
		return validTimedQuery(rawQuery, maxSeconds)
	}
}

// validTimedQuery accepts exactly one bounded whole-second duration.
func validTimedQuery(rawQuery string, maxSeconds int) bool {
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return false
	}

	if len(query) != 1 || len(query["seconds"]) != 1 {
		return false
	}

	seconds, err := strconv.Atoi(query.Get("seconds"))

	return err == nil && seconds >= 1 && seconds <= maxSeconds
}
