package cloudconnexa

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/openvpn/cloudconnexa-go-client/v2/cloudconnexa"
)

// isNotFoundErr reports whether the API rejected the request with HTTP 404.
// The client surfaces a missing resource as an error rather than (nil, nil).
func isNotFoundErr(err error) bool {
	var apiErr *cloudconnexa.ErrClientResponse
	return errors.As(err, &apiErr) && apiErr.StatusCode() == http.StatusNotFound
}

func hasAPIErrorCode(err error, field, code string) bool {
	var apiErr *cloudconnexa.ErrClientResponse
	if !errors.As(err, &apiErr) || apiErr.StatusCode() != http.StatusBadRequest {
		return false
	}
	var body struct {
		ErrorDetails map[string][]struct {
			ErrorCode string `json:"errorCode"`
		} `json:"errorDetails"`
	}
	if json.Unmarshal([]byte(apiErr.Body()), &body) != nil {
		return false
	}
	for _, detail := range body.ErrorDetails[field] {
		if detail.ErrorCode == code {
			return true
		}
	}
	return false
}
