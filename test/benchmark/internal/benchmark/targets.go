package benchmark

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
)

// loadURLs reads the actual IDs returned by the disposable database seed.
func loadURLs(base, path string) ([]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close() // nolint:errcheck

	var urls []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		id := strings.TrimSpace(scanner.Text())
		if len(id) != 36 || strings.ContainsAny(id, "/?#% ") {
			return nil, fmt.Errorf("invalid signal ID in seed file: %q", id)
		}
		urls = append(urls, strings.TrimRight(base, "/")+"/ping/"+id)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(urls) == 0 {
		return nil, errors.New("no benchmark signal IDs")
	}
	return urls, nil
}
