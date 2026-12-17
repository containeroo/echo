package config

// WALCompression selects PostgreSQL compression for full-page images in the WAL.
type WALCompression string

const (
	// WALCompressionDefault leaves the PostgreSQL setting unchanged.
	WALCompressionDefault WALCompression = ""
	// WALCompressionOff disables compression.
	WALCompressionOff WALCompression = "off"
	// WALCompressionOn preserves PostgreSQL's shorthand for pglz.
	WALCompressionOn WALCompression = "on"
	// WALCompressionPGLZ selects PostgreSQL's built-in compression algorithm.
	WALCompressionPGLZ WALCompression = "pglz"
	// WALCompressionLZ4 selects LZ4 compression.
	WALCompressionLZ4 WALCompression = "lz4"
	// WALCompressionZstd selects Zstandard compression.
	WALCompressionZstd WALCompression = "zstd"
)
