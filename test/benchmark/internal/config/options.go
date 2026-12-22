package config

import "github.com/containeroo/echo/test/internal/profile/protocol"

// ClientLocation selects where the benchmark generates HTTP traffic.
type ClientLocation string

const (
	// ClientHost runs the load generator on the host.
	ClientHost ClientLocation = "host"
	// ClientDocker runs it on the isolated Docker network.
	ClientDocker ClientLocation = "docker"
)

// Layout controls how Echo roles are assigned to replicas.
type Layout string

const (
	// LayoutCombined runs every role in each replica.
	LayoutCombined Layout = "combined"
	// LayoutSplit separates ingestion, serving and background work.
	LayoutSplit Layout = "split"
)

// EventIndex selects the timestamp index used by the fixture.
type EventIndex string

const (
	// EventIndexBTree restores the legacy B-tree index.
	EventIndexBTree EventIndex = "btree"
	// EventIndexBRIN uses the default block range index.
	EventIndexBRIN EventIndex = "brin"
)

// ProfileOff disables capture without adding a disabled mode to the profiling server.
const ProfileOff protocol.Mode = "off"
