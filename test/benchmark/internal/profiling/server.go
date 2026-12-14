package profiling

import (
	"crypto/subtle"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"net/url"
	"runtime"
	"strconv"
	"time"
)

// Start opens only the selected profile on an authenticated, dedicated listener.
func Start(address string, mode Mode, token string) (*http.Server, error) {
	if !mode.Valid() || len(token) < 32 {
		return nil, errors.New("profiling requires a supported mode and a token of at least 32 bytes")
	}

	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}

	enableSampling(mode)

	server := &http.Server{
		Addr:              listener.Addr().String(),
		Handler:           handler(mode, token),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      MaxDuration + 15*time.Second,
		IdleTimeout:       5 * time.Second,
		MaxHeaderBytes:    8192,
	}

	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("benchmark profiling listener failed", "error", err)
		}
	}()

	return server, nil
}

// enableSampling activates only the optional runtime sampler needed for this run.
func enableSampling(mode Mode) {
	switch mode {
	case Mutex:
		runtime.SetMutexProfileFraction(MutexFraction)
	case Block:
		runtime.SetBlockProfileRate(BlockRate)
	}
}

// handler exposes one bounded binary profile without the default pprof index or other handlers.
func handler(mode Mode, token string) http.Handler {
	mux := http.NewServeMux()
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
func profileHandler(mode Mode) http.Handler {
	switch mode {
	case CPU:
		return http.HandlerFunc(pprof.Profile)
	case Trace:
		return http.HandlerFunc(pprof.Trace)
	default:
		return pprof.Handler(string(mode))
	}
}

// validQuery restricts timed profiles to bounded binary captures and heap to a non-forced snapshot.
func validQuery(mode Mode, r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	if mode == Heap {
		return r.URL.RawQuery == ""
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return false
	}
	seconds, err := strconv.Atoi(query.Get("seconds"))
	if err != nil || seconds < 1 || seconds > int(MaxDuration/time.Second) {
		return false
	}
	return len(query) == 1 && len(query["seconds"]) == 1 && mode.ValidDuration(time.Duration(seconds)*time.Second)
}
