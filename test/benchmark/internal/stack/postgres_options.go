package stack

import (
	"strconv"
	"strings"
)

// postgresArguments builds the database overrides and preloads each enabled extension once.
func (h *Stack) postgresArguments() []string {
	var args postgresOptions
	args.set("wal_compression", string(h.settings.WALCompression))
	args.set("max_wal_size", h.settings.MaxWAL)
	args.set("checkpoint_timeout", h.settings.Checkpoint)
	args.set("shared_buffers", h.settings.SharedBuffers)
	args.set("wal_buffers", h.settings.WALBuffers)
	args.set("max_connections", h.settings.MaxConnections)

	var libraries []string
	if h.settings.Diagnostics {
		libraries = append(libraries, "pg_stat_statements")
		args.set("track_wal_io_timing", "on")
	}

	if h.settings.Explain {
		libraries = append(libraries, "auto_explain")
		args.enableExplain(h.settings.ExplainRate)
	}

	args.set("shared_preload_libraries", strings.Join(libraries, ","))
	return args
}

// postgresOptions holds ordered PostgreSQL command-line overrides.
type postgresOptions []string

// set leaves the server default in effect when the value is empty.
func (args *postgresOptions) set(name, value string) {
	if value == "" {
		return
	}

	*args = append(*args, "-c", name+"="+value)
}

// enableExplain logs sampled execution plans without query parameters or per-node timing.
func (args *postgresOptions) enableExplain(rate float64) {
	args.set("auto_explain.log_min_duration", "0")
	args.set("auto_explain.log_analyze", "on")
	args.set("auto_explain.log_buffers", "on")
	args.set("auto_explain.log_timing", "off")
	args.set("auto_explain.sample_rate", strconv.FormatFloat(rate, 'g', -1, 64))
	args.set("auto_explain.log_parameter_max_length", "0")
	args.set("log_autovacuum_min_duration", "0")
}
