package cloudconnexa

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/openvpn/cloudconnexa-go-client/v2/cloudconnexa"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const missingID = "missing-id"

func TestUnitIsNotFoundErr(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		want   bool
	}{
		"404":                             {http.StatusNotFound, `{}`, true},
		"400 network not found":           {http.StatusBadRequest, badRequestBody("host", "9-11-6"), true},
		"400 access group not found":      {http.StatusBadRequest, badRequestBody("accessGroup", "12-11-2"), true},
		"400 entity not found, any field": {http.StatusBadRequest, badRequestBody("id", "21-11-15"), true},
		"400 other code":                  {http.StatusBadRequest, badRequestBody("host", "9-11-1"), false},
		"400 not JSON":                    {http.StatusBadRequest, `oops`, false},
		"500 with not-found code":         {http.StatusInternalServerError, badRequestBody("host", "9-11-6"), false},
	} {
		t.Run(name, func(t *testing.T) {
			c := newHostUnitTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			_, err := c.Hosts.Get("host-id")
			require.Error(t, err)
			assert.Equal(t, tc.want, isNotFoundErr(err))
		})
	}
	assert.True(t, isNotFoundErr(fmt.Errorf("read: %w", cloudconnexa.ErrUserGroupNotFound)))
	assert.False(t, isNotFoundErr(nil))
}

func TestUnitResources_DeletedOutsideTerraform(t *testing.T) {
	for name, r := range Provider().ResourcesMap {
		if name == "cloudconnexa_settings" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			c := newHostUnitTestClient(t, missingResourceHandler())
			d := r.TestResourceData()
			for _, parent := range []string{"user_id", "network_id", "host_id"} {
				if _, ok := r.Schema[parent]; ok {
					require.NoError(t, d.Set(parent, "parent-id"))
				}
			}

			d.SetId(missingID)
			diags := r.ReadContext(context.Background(), d, c)
			require.False(t, diags.HasError(), "read: %v", diags)
			assert.Empty(t, d.Id())

			d.SetId(missingID)
			diags = r.DeleteContext(context.Background(), d, c)
			require.False(t, diags.HasError(), "delete: %v", diags)
		})
	}
}

func missingResourceHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, missingID) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(badRequestBody("entity", "9-11-6")))
			return
		}
		_, _ = w.Write([]byte(`{"content":[],"totalPages":0}`))
	})
}

func badRequestBody(field, code string) string {
	return fmt.Sprintf(`{"errorDetails":{%q:[{"errorCode":%q,"message":"not found","params":{}}]},"errorMessage":"Request validation failed","statusError":"Bad Request"}`, field, code)
}
