package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	httpclient "github.com/developer-overheid-nl/don-api-register/pkg/api_client/helpers/httpclient"
	"github.com/developer-overheid-nl/don-register-common/v2/env"
)

const maxToolsResponseBytes int64 = 20 << 20

func buildToolsURL(endpoint string) (*url.URL, error) {
	base := env.String("TOOLS_API_ENDPOINT", "")
	if base == "" {
		return nil, errors.New("missing TOOLS_API_ENDPOINT env var")
	}
	pu, err := url.Parse(base)
	if err != nil {
		return nil, fmt.Errorf("invalid TOOLS_API_ENDPOINT: %w", err)
	}
	pu.Path = path.Join(pu.Path, endpoint)
	return pu, nil
}

func doToolsJSONRequest(ctx context.Context, endpoint string, payload any, accept string) (data []byte, headers http.Header, err error) {
	pu, err := buildToolsURL(endpoint)
	if err != nil {
		return nil, nil, err
	}
	buf, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, err
	}
	reader := strings.NewReader(string(buf))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, pu.String(), reader)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if accept == "" {
		accept = "application/json"
	}
	req.Header.Set("Accept", accept)
	if token := env.String("X_API_KEY", ""); token != "" {
		req.Header.Set("X-api-key", token)
	}

	resp, err := httpclient.HTTPClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("close tools response body: %w", closeErr)
		}
	}()

	data, err = io.ReadAll(io.LimitReader(resp.Body, maxToolsResponseBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(data)) > maxToolsResponseBytes {
		return nil, nil, fmt.Errorf("tools response exceeds 20 MiB: %s", endpoint)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("tools %s request failed: %s body=%s", endpoint, resp.Status, string(data))
	}
	return data, resp.Header.Clone(), nil
}
