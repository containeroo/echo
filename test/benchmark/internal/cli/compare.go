package cli

import appkitconfig "github.com/containeroo/appkit/config"

// CompareConfig identifies the two saved reports to compare.
type CompareConfig struct {
	// Baseline is the baseline JSON file.
	Baseline string
	// Candidate is the candidate JSON file.
	Candidate string
}

// ParseCompare registers and parses comparison flags.
func ParseCompare(args []string, version string) (CompareConfig, error) {
	var config CompareConfig
	tf := appkitconfig.NewFlagSet("echo-benchmark-compare", "ECHO_BENCHMARK_COMPARE", version)
	tf.NoPositional()
	tf.StringVar(&config.Baseline, "baseline", "", "Baseline benchmark JSON file").Required()
	tf.StringVar(&config.Candidate, "candidate", "", "Candidate benchmark JSON file").Required()
	if err := tf.Parse(args); err != nil {
		return CompareConfig{}, err
	}
	return config, nil
}
