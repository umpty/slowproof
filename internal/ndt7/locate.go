package ndt7

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// MLabLocate is where M-Lab says which servers to test against.
const MLabLocate = "https://locate.measurementlab.net"

const (
	locateTimeout = 15 * time.Second
	locateLimit   = 1 << 20
	locateRoute   = "/v2/nearest/ndt/ndt7"
	downloadKey   = "wss:///ndt/v7/download"
	uploadKey     = "wss:///ndt/v7/upload"
	plainDownload = "ws:///ndt/v7/download" //nolint:revive // only the computer itself may be reached this way, CheckAddress sees to it
	plainUpload   = "ws:///ndt/v7/upload"   //nolint:revive // as above
)

type locateResult struct {
	URLs map[string]string `json:"urls"`
}

type locateAnswer struct {
	Results []locateResult `json:"results"`
}

// Locate asks the service which servers are nearest, and returns their addresses in the order given.
// The request tells the service the public address of this computer, which is why the caller asks the user first.
func Locate(ctx context.Context, client *http.Client, base, userAgent string) ([]Target, error) {
	ctx, cancel := context.WithTimeout(ctx, locateTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+locateRoute, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("asking where to test: %w", err)
	}

	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Accept", "application/json")

	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("asking where to test: %w", err)
	}

	defer response.Body.Close() //nolint:errcheck // the answer was read or refused already

	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return nil, fmt.Errorf("%w: the service said %d", ErrRefused, response.StatusCode)
	default:
		return nil, fmt.Errorf("%w: the service said %d", ErrProtocol, response.StatusCode)
	}

	var answer locateAnswer
	if err := json.NewDecoder(io.LimitReader(response.Body, locateLimit)).Decode(&answer); err != nil {
		return nil, fmt.Errorf("%w: reading the answer: %w", ErrProtocol, err)
	}

	return pick(&answer)
}

func pick(answer *locateAnswer) ([]Target, error) {
	var targets []Target

	for _, result := range answer.Results {
		target := Target{
			Download: first(result.URLs[downloadKey], result.URLs[plainDownload]),
			Upload:   first(result.URLs[uploadKey], result.URLs[plainUpload]),
		}

		_, downloadErr := CheckAddress(target.Download)
		_, uploadErr := CheckAddress(target.Upload)

		if downloadErr == nil && uploadErr == nil {
			targets = append(targets, target)
		}
	}

	if len(targets) == 0 {
		return nil, fmt.Errorf("%w: the service named no server", ErrProtocol)
	}

	return targets, nil
}

func first(preferred, other string) string {
	if preferred != "" {
		return preferred
	}

	return other
}
