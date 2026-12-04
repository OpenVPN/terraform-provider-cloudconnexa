package cloudconnexa

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/openvpn/cloudconnexa-go-client/v2/cloudconnexa"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	cnDeviceResponse           = `{"id":"dev-1","name":"laptop","userId":"user-1","cn":"api-cn"}`
	cnHostConnectorResponse    = `{"id":"conn-9","name":"host-connector","networkItemId":"host-1","networkItemType":"HOST","vpnRegionId":"us-east-1","cn":"api-cn"}`
	cnNetworkConnectorResponse = `{"id":"conn-1","name":"test-connector","networkItemId":"net-1","networkItemType":"NETWORK","vpnRegionId":"us-east-1","tunnelingProtocol":"OPENVPN","cn":"api-cn"}`
)

func cnEchoHandler(body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/profile") || strings.HasSuffix(r.URL.Path, "/profile/encrypt") {
			_, _ = w.Write([]byte("profile-or-token"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})
}

func cnUpdateData(t *testing.T, res *schema.Resource, id string, from, to map[string]interface{}) *schema.ResourceData {
	t.Helper()
	seed := schema.TestResourceDataRaw(t, res.Schema, from)
	seed.SetId(id)
	state := seed.State()
	require.NotNil(t, state)

	diff, err := res.Diff(context.Background(), state, terraform.NewResourceConfigRaw(to), nil)
	require.NoError(t, err)
	require.NotNil(t, diff, "expected a diff between the two configurations")

	d, err := schema.InternalMap(res.Schema).Data(state, diff)
	require.NoError(t, err)
	return d
}

func withCN(base map[string]interface{}, cn string) map[string]interface{} {
	out := map[string]interface{}{}
	for k, v := range base {
		out[k] = v
	}
	if cn != "" {
		out["cn"] = cn
	}
	return out
}

func TestUnitValidateCN(t *testing.T) {
	valid := []string{"a", "device.example.com", "CN with inner spaces", strings.Repeat("x", 64)}
	for _, v := range valid {
		_, errs := validateCN(v, "cn")
		assert.Empty(t, errs, "%q should be valid", v)
	}

	invalid := []string{"", strings.Repeat("x", 65), " leading", "trailing ", "\ttab", "newline\n"}
	for _, v := range invalid {
		_, errs := validateCN(v, "cn")
		assert.NotEmpty(t, errs, "%q should be rejected", v)
	}
}

func TestUnitCNSchema(t *testing.T) {
	for name, res := range map[string]*schema.Resource{
		"device":            resourceDevice(),
		"host_connector":    resourceHostConnector(),
		"network_connector": resourceNetworkConnector(),
	} {
		t.Run(name, func(t *testing.T) {
			s := res.Schema["cn"]
			require.NotNil(t, s)
			assert.True(t, s.Optional)
			assert.False(t, s.Computed, "removing cn from the configuration must remove it from the API")
			assert.NotNil(t, s.ValidateFunc)
		})
	}

	for name, res := range map[string]*schema.Resource{
		"device":            dataSourceDevice(),
		"host_connector":    dataSourceHostConnector(),
		"network_connector": dataSourceNetworkConnector(),
	} {
		t.Run("data_source_"+name, func(t *testing.T) {
			s := res.Schema["cn"]
			require.NotNil(t, s)
			assert.True(t, s.Computed)
		})
	}

	devices := dataSourceDevices().Schema["devices"].Elem.(*schema.Resource)
	require.NotNil(t, devices.Schema["cn"])
	assert.True(t, devices.Schema["cn"].Computed)
}

func TestUnitNetworkConnectorCN_ConflictsWithIpSec(t *testing.T) {
	config := terraform.NewResourceConfigRaw(map[string]interface{}{
		"name":          "test-connector",
		"network_id":    "net-1",
		"vpn_region_id": "us-east-1",
		"cn":            "connector.example.com",
		"ipsec_config": []interface{}{ipSecConfigBlock(withAttrs(fullIpSecConfig(), map[string]cty.Value{
			"auto_initiate": cty.True,
		}))},
	})

	diags := resourceNetworkConnector().Validate(config)
	require.True(t, diags.HasError())
	assert.Contains(t, diags[0].Summary+diags[0].Detail, "conflicts with ipsec_config")
}

func TestUnitDeviceCN(t *testing.T) {
	base := map[string]interface{}{"user_id": "user-1", "name": "laptop"}
	path := "/api/v1/devices/dev-1"

	t.Run("create sends cn", func(t *testing.T) {
		c, captured := newNetworkConnectorTestClient(t, cnEchoHandler(cnDeviceResponse))
		d := schema.TestResourceDataRaw(t, resourceDevice().Schema, withCN(base, "device.example.com"))

		diags := resourceDeviceCreate(context.Background(), d, c)
		require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

		assert.Equal(t, "device.example.com", captured.bodyFor(t, http.MethodPost, "/api/v1/devices")["cn"])
		assert.Equal(t, "api-cn", d.Get("cn"), "read must store the cn returned by the API")
	})

	cases := map[string]struct {
		from, to map[string]interface{}
		wantCN   interface{}
	}{
		"change":    {withCN(base, "old"), withCN(base, "new"), "new"},
		"remove":    {withCN(base, "old"), base, nil},
		"name only": {withCN(base, "kept"), withCN(map[string]interface{}{"user_id": "user-1", "name": "renamed"}, "kept"), "kept"},
	}
	for name, tc := range cases {
		t.Run("update "+name, func(t *testing.T) {
			c, captured := newNetworkConnectorTestClient(t, cnEchoHandler(cnDeviceResponse))
			d := cnUpdateData(t, resourceDevice(), "dev-1", tc.from, tc.to)

			diags := resourceDeviceUpdate(context.Background(), d, c)
			require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

			body := captured.bodyFor(t, http.MethodPut, path)
			if tc.wantCN == nil {
				assert.NotContains(t, body, "cn")
			} else {
				assert.Equal(t, tc.wantCN, body["cn"])
			}
		})
	}

	t.Run("data sources", func(t *testing.T) {
		c, _ := newNetworkConnectorTestClient(t, cnEchoHandler(cnDeviceResponse))
		d := schema.TestResourceDataRaw(t, dataSourceDevice().Schema, map[string]interface{}{
			"device_id": "dev-1",
			"user_id":   "user-1",
		})
		diags := dataSourceDeviceRead(context.Background(), d, c)
		require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.Equal(t, "api-cn", d.Get("cn"))
	})
}

func TestUnitFlattenDevicesCN(t *testing.T) {
	c, _ := newNetworkConnectorTestClient(t, cnEchoHandler(cnDeviceResponse))
	device, err := c.Devices.GetByID("user-1", "dev-1")
	require.NoError(t, err)

	flattened := flattenDevices([]cloudconnexa.DeviceDetail{*device})
	assert.Equal(t, "api-cn", flattened[0].(map[string]interface{})["cn"])
}

func TestUnitHostConnectorCN(t *testing.T) {
	base := map[string]interface{}{"name": "host-connector", "host_id": "host-1", "vpn_region_id": "us-east-1"}
	path := "/api/v1/hosts/connectors/conn-9"

	t.Run("create sends cn", func(t *testing.T) {
		c, captured := newNetworkConnectorTestClient(t, cnEchoHandler(cnHostConnectorResponse))
		d := schema.TestResourceDataRaw(t, resourceHostConnector().Schema, withCN(base, "connector.example.com"))

		diags := resourceHostConnectorCreate(context.Background(), d, c)
		require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

		assert.Equal(t, "connector.example.com", captured.bodyFor(t, http.MethodPost, "/api/v1/hosts/connectors")["cn"])
	})

	cases := map[string]struct {
		from, to map[string]interface{}
		wantCN   interface{}
	}{
		"change":    {withCN(base, "old"), withCN(base, "new"), "new"},
		"remove":    {withCN(base, "old"), base, nil},
		"name only": {withCN(base, "kept"), withCN(map[string]interface{}{"name": "renamed", "host_id": "host-1", "vpn_region_id": "us-east-1"}, "kept"), "kept"},
	}
	for name, tc := range cases {
		t.Run("update "+name, func(t *testing.T) {
			c, captured := newNetworkConnectorTestClient(t, cnEchoHandler(cnHostConnectorResponse))
			d := cnUpdateData(t, resourceHostConnector(), "conn-9", tc.from, tc.to)

			diags := resourceHostConnectorUpdate(context.Background(), d, c)
			require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

			body := captured.bodyFor(t, http.MethodPut, path)
			if tc.wantCN == nil {
				assert.NotContains(t, body, "cn")
			} else {
				assert.Equal(t, tc.wantCN, body["cn"])
			}
			assert.Equal(t, "api-cn", d.Get("cn"))
		})
	}

	t.Run("data source", func(t *testing.T) {
		c, _ := newNetworkConnectorTestClient(t, cnEchoHandler(cnHostConnectorResponse))
		d := schema.TestResourceDataRaw(t, dataSourceHostConnector().Schema, map[string]interface{}{"id": "conn-9"})
		diags := dataSourceHostConnectorRead(context.Background(), d, c)
		require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.Equal(t, "api-cn", d.Get("cn"))
	})
}

func TestUnitNetworkConnectorCN(t *testing.T) {
	base := map[string]interface{}{"name": "test-connector", "network_id": "net-1", "vpn_region_id": "us-east-1"}
	path := "/api/v1/networks/connectors/conn-1"

	t.Run("create sends cn", func(t *testing.T) {
		c, captured := newNetworkConnectorTestClient(t, cnEchoHandler(cnNetworkConnectorResponse))
		d := schema.TestResourceDataRaw(t, resourceNetworkConnector().Schema, withCN(base, "connector.example.com"))

		diags := resourceNetworkConnectorCreate(context.Background(), d, c)
		require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

		assert.Equal(t, "connector.example.com", captured.bodyFor(t, http.MethodPost, "/api/v1/networks/connectors")["cn"])
	})

	cases := map[string]struct {
		from, to map[string]interface{}
		wantCN   interface{}
	}{
		"change":    {withCN(base, "old"), withCN(base, "new"), "new"},
		"remove":    {withCN(base, "old"), base, nil},
		"name only": {withCN(base, "kept"), withCN(map[string]interface{}{"name": "renamed", "network_id": "net-1", "vpn_region_id": "us-east-1"}, "kept"), "kept"},
	}
	for name, tc := range cases {
		t.Run("update "+name, func(t *testing.T) {
			c, captured := newNetworkConnectorTestClient(t, cnEchoHandler(cnNetworkConnectorResponse))
			d := cnUpdateData(t, resourceNetworkConnector(), "conn-1", tc.from, tc.to)

			diags := resourceNetworkConnectorUpdate(context.Background(), d, c)
			require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

			body := captured.bodyFor(t, http.MethodPut, path)
			if tc.wantCN == nil {
				assert.NotContains(t, body, "cn")
			} else {
				assert.Equal(t, tc.wantCN, body["cn"])
			}
			assert.Equal(t, "api-cn", d.Get("cn"))
		})
	}

	t.Run("data source", func(t *testing.T) {
		c, _ := newNetworkConnectorTestClient(t, cnEchoHandler(cnNetworkConnectorResponse))
		d := schema.TestResourceDataRaw(t, dataSourceNetworkConnector().Schema, map[string]interface{}{"id": "conn-1"})
		diags := dataSourceNetworkConnectorRead(context.Background(), d, c)
		require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
		assert.Equal(t, "api-cn", d.Get("cn"))
	})
}
