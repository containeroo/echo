package load

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
	"uuid"
)

// Targets reads the actual IDs returned by the disposable database seed.
func Targets(listeners []string, path string) ([][]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close() // nolint:errcheck

	urls := make([][]string, len(listeners))
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		id := strings.TrimSpace(scanner.Text())

		if _, err := uuid.Parse(id); len(id) != 36 || err != nil {
			return nil, fmt.Errorf("invalid signal ID in seed file: %q", id)
		}

		for i, base := range listeners {
			urls[i] = append(urls[i], strings.TrimRight(base, "/")+"/ping/"+id)
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	if len(urls) == 0 || len(urls[0]) == 0 {
		return nil, errors.New("no benchmark signal IDs")
	}
	return urls, nil
}
