package cloudconnexa

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/openvpn/cloudconnexa-go-client/v2/cloudconnexa"
)

var notFoundErrorCodes = []string{"9-11-6", "12-11-2", "21-11-15"}

// isNotFoundErr reports whether the API rejected the request because the resource does not exist:
// HTTP 404, or HTTP 400 carrying one of the API's not-found error codes.
// The client surfaces a missing resource as an error rather than (nil, nil).
func isNotFoundErr(err error) bool {
	if errors.Is(err, cloudconnexa.ErrUserGroupNotFound) {
		return true
	}
	var apiErr *cloudconnexa.ErrClientResponse
	if !errors.As(err, &apiErr) {
		return false
	}
	switch apiErr.StatusCode() {
	case http.StatusNotFound:
		return true
	case http.StatusBadRequest:
		return hasNotFoundErrorCode(apiErr.Body())
	}
	return false
}

func hasNotFoundErrorCode(body string) bool {
	var response struct {
		ErrorDetails map[string][]struct {
			ErrorCode string `json:"errorCode"`
		} `json:"errorDetails"`
	}
	if json.Unmarshal([]byte(body), &response) != nil {
		return false
	}
	for _, details := range response.ErrorDetails {
		for _, detail := range details {
			if slices.Contains(notFoundErrorCodes, detail.ErrorCode) {
				return true
			}
		}
	}
	return false
}
