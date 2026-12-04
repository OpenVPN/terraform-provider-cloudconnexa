package cloudconnexa

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/openvpn/cloudconnexa-go-client/v2/cloudconnexa"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fullDevicePostureConfig() map[string]interface{} {
	return map[string]interface{}{
		"name":            "full",
		"description":     "all checks",
		"user_groups_ids": []interface{}{"ug-2", "ug-1"},
		"windows": []interface{}{map[string]interface{}{
			"allowed":                 true,
			"version":                 []interface{}{map[string]interface{}{"version": "10.0.19045", "condition": "GTE"}},
			"antiviruses":             []interface{}{"MICROSOFT_DEFENDER", "CORTEX_XDR"},
			"custom_antiviruses":      []interface{}{"Trend Micro Security"},
			"disk_encryption":         []interface{}{map[string]interface{}{"type": "SPECIFIC_VOLUME", "volume": "C"}},
			"certificate":             "corp-cert",
			"openvpn_connect_version": []interface{}{map[string]interface{}{"version": "3.5.0", "condition": "GTE"}},
		}},
		"macos": []interface{}{map[string]interface{}{
			"allowed":                 true,
			"version":                 []interface{}{map[string]interface{}{"version": "14.0", "condition": "GTE"}},
			"antiviruses":             []interface{}{"SENTINEL_ONE"},
			"disk_encrypted":          true,
			"certificate":             "mac-cert",
			"openvpn_connect_version": []interface{}{map[string]interface{}{"version": "3.6.1", "condition": "EQUAL"}},
			"processes": []interface{}{map[string]interface{}{
				"paths":     []interface{}{"/Applications/CrowdStrike Falcon.app", "falcond"},
				"condition": "AND",
			}},
		}},
		"linux": []interface{}{map[string]interface{}{
			"allowed":        true,
			"kernel_version": []interface{}{map[string]interface{}{"version": "6.8.0", "condition": "GTE"}},
			"distribution": []interface{}{
				map[string]interface{}{
					"name":    "ubuntu",
					"version": []interface{}{map[string]interface{}{"version": "24.04", "condition": "GTE"}},
				},
				map[string]interface{}{"name": "arch"},
			},
		}},
		"android": []interface{}{map[string]interface{}{
			"allowed":                 true,
			"version":                 []interface{}{map[string]interface{}{"version": "13", "condition": "GTE"}},
			"openvpn_connect_version": []interface{}{map[string]interface{}{"version": "3.4", "condition": "LTE"}},
		}},
		"ios": []interface{}{map[string]interface{}{
			"allowed": false,
		}},
	}
}

func fullDevicePosture() cloudconnexa.DevicePosture {
	version := func(v, condition string) *cloudconnexa.DevicePostureVersion {
		return &cloudconnexa.DevicePostureVersion{Version: v, Condition: condition}
	}
	return cloudconnexa.DevicePosture{
		Name:          "full",
		Description:   "all checks",
		UserGroupsIDs: []string{"ug-1", "ug-2"},
		Windows: &cloudconnexa.DevicePostureWindows{
			Allowed:               true,
			Version:               version("10.0.19045", "GTE"),
			Antiviruses:           []string{"CORTEX_XDR", "MICROSOFT_DEFENDER"},
			CustomAntiviruses:     []string{"Trend Micro Security"},
			DiskEncryption:        &cloudconnexa.DiskEncryption{Type: "SPECIFIC_VOLUME", Volume: "C"},
			Certificate:           "corp-cert",
			OpenVPNConnectVersion: version("3.5.0", "GTE"),
		},
		MacOS: &cloudconnexa.DevicePostureMacOS{
			Allowed:               true,
			Version:               version("14.0", "GTE"),
			Antiviruses:           []string{"SENTINEL_ONE"},
			DiskEncrypted:         true,
			Certificate:           "mac-cert",
			OpenVPNConnectVersion: version("3.6.1", "EQUAL"),
			Processes:             &cloudconnexa.ProcessCheck{Paths: []string{"/Applications/CrowdStrike Falcon.app", "falcond"}, Condition: "AND"},
		},
		Linux: &cloudconnexa.DevicePostureLinux{
			Allowed:       true,
			KernelVersion: version("6.8.0", "GTE"),
			Distributions: []cloudconnexa.LinuxDistribution{
				{Name: "ubuntu", Version: version("24.04", "GTE")},
				{Name: "arch"},
			},
		},
		Android: &cloudconnexa.DevicePostureMobile{
			Allowed:               true,
			Version:               version("13", "GTE"),
			OpenVPNConnectVersion: version("3.4", "LTE"),
		},
		IOS: &cloudconnexa.DevicePostureMobile{Allowed: false},
	}
}

func sortDevicePostureSets(dp *cloudconnexa.DevicePosture) {
	sort.Strings(dp.UserGroupsIDs)
	if dp.Windows != nil {
		sort.Strings(dp.Windows.Antiviruses)
		sort.Strings(dp.Windows.CustomAntiviruses)
	}
	if dp.MacOS != nil {
		sort.Strings(dp.MacOS.Antiviruses)
		if dp.MacOS.Processes != nil {
			sort.Strings(dp.MacOS.Processes.Paths)
		}
	}
}

func decodeDevicePosture(t *testing.T, r *http.Request) cloudconnexa.DevicePosture {
	t.Helper()
	body, err := io.ReadAll(r.Body)
	require.NoError(t, err)
	var dp cloudconnexa.DevicePosture
	require.NoError(t, json.Unmarshal(body, &dp))
	sortDevicePostureSets(&dp)
	return dp
}

func writeDevicePosture(t *testing.T, w http.ResponseWriter, dp cloudconnexa.DevicePosture) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	require.NoError(t, json.NewEncoder(w).Encode(dp))
}

func devicePostureServer(t *testing.T, stored *cloudconnexa.DevicePosture, requests *[]cloudconnexa.DevicePosture) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/device-postures":
			dp := decodeDevicePosture(t, r)
			*requests = append(*requests, dp)
			dp.ID = "dp-1"
			*stored = dp
			writeDevicePosture(t, w, dp)
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/device-postures/dp-1":
			dp := decodeDevicePosture(t, r)
			*requests = append(*requests, dp)
			dp.ID = "dp-1"
			*stored = dp
			writeDevicePosture(t, w, dp)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/device-postures/dp-1":
			writeDevicePosture(t, w, *stored)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/device-postures":
			w.Header().Set("Content-Type", "application/json")
			require.NoError(t, json.NewEncoder(w).Encode(cloudconnexa.DevicePosturePageResponse{
				Content:    []cloudconnexa.DevicePosture{*stored},
				TotalPages: 1,
			}))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/device-postures/dp-1":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func devicePostureState(t *testing.T, d *schema.ResourceData) cloudconnexa.DevicePosture {
	t.Helper()
	dp := *expandDevicePosture(d)
	sortDevicePostureSets(&dp)
	return dp
}

func TestUnitResourceDevicePostureCreate_FullPolicy(t *testing.T) {
	var stored cloudconnexa.DevicePosture
	var requests []cloudconnexa.DevicePosture
	c := newHostUnitTestClient(t, devicePostureServer(t, &stored, &requests))
	d := schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, fullDevicePostureConfig())

	diags := resourceDevicePostureCreate(context.Background(), d, c)
	require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

	assert.Equal(t, "dp-1", d.Id())
	require.Len(t, requests, 1)
	assert.Equal(t, fullDevicePosture(), requests[0])
	assert.Equal(t, fullDevicePosture(), devicePostureState(t, d))
	assert.Len(t, d.Get("ios").([]interface{}), 1, "a configured ios block must stay in state")
}

func TestUnitResourceDevicePostureCreate_OmittedOSBlocksAreDisallowed(t *testing.T) {
	var stored cloudconnexa.DevicePosture
	var requests []cloudconnexa.DevicePosture
	c := newHostUnitTestClient(t, devicePostureServer(t, &stored, &requests))
	d := schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, map[string]interface{}{
		"name":    "windows only",
		"windows": []interface{}{map[string]interface{}{"allowed": true}},
	})

	diags := resourceDevicePostureCreate(context.Background(), d, c)
	require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

	require.Len(t, requests, 1)
	assert.Equal(t, cloudconnexa.DevicePosture{
		Name:          "windows only",
		UserGroupsIDs: []string{},
		Windows:       &cloudconnexa.DevicePostureWindows{Allowed: true},
		MacOS:         &cloudconnexa.DevicePostureMacOS{},
		Linux:         &cloudconnexa.DevicePostureLinux{},
		Android:       &cloudconnexa.DevicePostureMobile{},
		IOS:           &cloudconnexa.DevicePostureMobile{},
	}, requests[0])
	for _, block := range []string{"macos", "linux", "android", "ios"} {
		assert.Empty(t, d.Get(block), "omitted %s block must stay out of state", block)
	}
	assert.Len(t, d.Get("windows").([]interface{}), 1)
}

func TestUnitResourceDevicePostureCreate_EmptyUserGroupsSentAsArray(t *testing.T) {
	dp := expandDevicePosture(schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, map[string]interface{}{"name": "x"}))
	body, err := json.Marshal(dp)
	require.NoError(t, err)
	assert.Contains(t, string(body), `"userGroupsIds":[]`)
}

func TestUnitResourceDevicePostureCreate_Error(t *testing.T) {
	c := newHostUnitTestClient(t, hostsHandlerError(http.StatusBadRequest))
	d := schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, map[string]interface{}{"name": "x"})

	diags := resourceDevicePostureCreate(context.Background(), d, c)
	assert.True(t, diags.HasError())
	assert.Empty(t, d.Id())
}

func TestUnitResourceDevicePostureRead_ImportKeepsOnlyMeaningfulBlocks(t *testing.T) {
	stored := cloudconnexa.DevicePosture{
		ID:            "dp-1",
		Name:          "from ui",
		UserGroupsIDs: []string{"ug-1"},
		Windows:       &cloudconnexa.DevicePostureWindows{Allowed: true},
		MacOS:         &cloudconnexa.DevicePostureMacOS{Allowed: false, DiskEncrypted: true},
		Linux:         &cloudconnexa.DevicePostureLinux{Allowed: false},
		Android: &cloudconnexa.DevicePostureMobile{
			Allowed: false,
			Version: &cloudconnexa.DevicePostureVersion{Version: "13", Condition: "GTE"},
		},
		IOS: &cloudconnexa.DevicePostureMobile{Allowed: false},
	}
	var requests []cloudconnexa.DevicePosture
	c := newHostUnitTestClient(t, devicePostureServer(t, &stored, &requests))
	d := schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, map[string]interface{}{})
	d.SetId("dp-1")

	diags := resourceDevicePostureRead(context.Background(), d, c)
	require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

	assert.Equal(t, "from ui", d.Get("name"))
	assert.Len(t, d.Get("windows").([]interface{}), 1)
	assert.Len(t, d.Get("macos").([]interface{}), 1, "disallowed block with checks must be kept")
	assert.Len(t, d.Get("android").([]interface{}), 1, "disallowed block with checks must be kept")
	assert.Empty(t, d.Get("linux"))
	assert.Empty(t, d.Get("ios"))
	assert.Equal(t, "13", d.Get("android.0.version.0.version"))
	assert.Equal(t, true, d.Get("macos.0.disk_encrypted"))
}

func TestUnitResourceDevicePostureRead_DefaultsProcessCondition(t *testing.T) {
	stored := fullDevicePosture()
	stored.ID = "dp-1"
	stored.MacOS.Processes.Condition = ""
	var requests []cloudconnexa.DevicePosture
	c := newHostUnitTestClient(t, devicePostureServer(t, &stored, &requests))
	d := schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, map[string]interface{}{})
	d.SetId("dp-1")

	diags := resourceDevicePostureRead(context.Background(), d, c)
	require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
	assert.Equal(t, cloudconnexa.ProcessConditionOr, d.Get("macos.0.processes.0.condition"))
}

func TestUnitResourceDevicePostureRead_NotFoundRemovesFromState(t *testing.T) {
	c := newHostUnitTestClient(t, hostsHandlerError(http.StatusNotFound))
	d := schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, map[string]interface{}{"name": "x"})
	d.SetId("dp-1")

	diags := resourceDevicePostureRead(context.Background(), d, c)
	require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
	assert.Empty(t, d.Id())
}

func TestUnitResourceDevicePostureRead_DeletedPolicyRemovesFromState(t *testing.T) {
	c := newHostUnitTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errorDetails":{"devicePosture":[{"errorCode":"21-11-15","message":"Entity was not found","params":{}}]},"errorMessage":"Request validation failed","statusError":"Bad Request"}`))
	}))
	d := schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, map[string]interface{}{"name": "x"})
	d.SetId("dp-1")

	diags := resourceDevicePostureRead(context.Background(), d, c)
	require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
	assert.Empty(t, d.Id())
}

func TestUnitResourceDevicePostureRead_ValidationErrorIsNotNotFound(t *testing.T) {
	c := newHostUnitTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errorDetails":{"id":[{"errorCode":"0-10-1","message":"Invalid id","params":{}}]},"errorMessage":"Request validation failed","statusError":"Bad Request"}`))
	}))
	d := schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, map[string]interface{}{"name": "x"})
	d.SetId("dp-1")

	diags := resourceDevicePostureRead(context.Background(), d, c)
	assert.True(t, diags.HasError())
	assert.Equal(t, "dp-1", d.Id())
}

func TestUnitResourceDevicePostureRead_Error(t *testing.T) {
	c := newHostUnitTestClient(t, hostsHandlerError(http.StatusInternalServerError))
	d := schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, map[string]interface{}{"name": "x"})
	d.SetId("dp-1")

	diags := resourceDevicePostureRead(context.Background(), d, c)
	assert.True(t, diags.HasError())
	assert.Equal(t, "dp-1", d.Id())
}

func TestUnitResourceDevicePostureUpdate_SendsWholePolicy(t *testing.T) {
	stored := fullDevicePosture()
	stored.ID = "dp-1"
	var requests []cloudconnexa.DevicePosture
	c := newHostUnitTestClient(t, devicePostureServer(t, &stored, &requests))
	config := fullDevicePostureConfig()
	config["description"] = "changed"
	d := schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, config)
	d.SetId("dp-1")

	diags := resourceDevicePostureUpdate(context.Background(), d, c)
	require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)

	want := fullDevicePosture()
	want.Description = "changed"
	require.Len(t, requests, 1)
	assert.Equal(t, want, requests[0])
	assert.Equal(t, "changed", d.Get("description"))
}

func TestUnitResourceDevicePostureUpdate_Error(t *testing.T) {
	c := newHostUnitTestClient(t, hostsHandlerError(http.StatusBadRequest))
	d := schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, map[string]interface{}{"name": "x"})
	d.SetId("dp-1")

	diags := resourceDevicePostureUpdate(context.Background(), d, c)
	assert.True(t, diags.HasError())
}

func TestUnitResourceDevicePostureDelete(t *testing.T) {
	var stored cloudconnexa.DevicePosture
	var requests []cloudconnexa.DevicePosture
	c := newHostUnitTestClient(t, devicePostureServer(t, &stored, &requests))
	d := schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, map[string]interface{}{"name": "x"})
	d.SetId("dp-1")

	diags := resourceDevicePostureDelete(context.Background(), d, c)
	assert.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
}

func TestUnitResourceDevicePostureDelete_NotFoundIsSuccess(t *testing.T) {
	c := newHostUnitTestClient(t, hostsHandlerError(http.StatusNotFound))
	d := schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, map[string]interface{}{"name": "x"})
	d.SetId("dp-1")

	diags := resourceDevicePostureDelete(context.Background(), d, c)
	assert.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
}

func TestUnitResourceDevicePostureDelete_Error(t *testing.T) {
	c := newHostUnitTestClient(t, hostsHandlerError(http.StatusInternalServerError))
	d := schema.TestResourceDataRaw(t, resourceDevicePosture().Schema, map[string]interface{}{"name": "x"})
	d.SetId("dp-1")

	diags := resourceDevicePostureDelete(context.Background(), d, c)
	assert.True(t, diags.HasError())
}

func TestUnitDataSourceDevicePostureRead(t *testing.T) {
	for _, lookup := range []map[string]interface{}{{"id": "dp-1"}, {"name": "full"}} {
		stored := fullDevicePosture()
		stored.ID = "dp-1"
		var requests []cloudconnexa.DevicePosture
		c := newHostUnitTestClient(t, devicePostureServer(t, &stored, &requests))
		d := schema.TestResourceDataRaw(t, dataSourceDevicePosture().Schema, lookup)

		diags := dataSourceDevicePostureRead(context.Background(), d, c)
		require.False(t, diags.HasError(), "unexpected diagnostics for %v: %v", lookup, diags)

		assert.Equal(t, "dp-1", d.Id())
		assert.Equal(t, fullDevicePosture(), devicePostureState(t, d), "lookup %v", lookup)
		assert.Len(t, d.Get("ios").([]interface{}), 1, "data source shows every OS block")
	}
}

func TestUnitDataSourceDevicePostureRead_NotFound(t *testing.T) {
	stored := fullDevicePosture()
	var requests []cloudconnexa.DevicePosture
	c := newHostUnitTestClient(t, devicePostureServer(t, &stored, &requests))
	d := schema.TestResourceDataRaw(t, dataSourceDevicePosture().Schema, map[string]interface{}{"name": "missing"})

	diags := dataSourceDevicePostureRead(context.Background(), d, c)
	assert.True(t, diags.HasError())
}

func TestUnitResourceDevicePostureValidation(t *testing.T) {
	windows := func(block map[string]interface{}) map[string]interface{} {
		block["allowed"] = true
		return map[string]interface{}{"name": "x", "windows": []interface{}{block}}
	}
	cases := map[string]struct {
		config  map[string]interface{}
		wantErr string
	}{
		"bad version format": {
			config:  windows(map[string]interface{}{"version": []interface{}{map[string]interface{}{"version": "10.0.1.2", "condition": "GTE"}}}),
			wantErr: "x, x.y or x.y.z",
		},
		"bad condition": {
			config:  windows(map[string]interface{}{"version": []interface{}{map[string]interface{}{"version": "10", "condition": "GT"}}}),
			wantErr: "condition",
		},
		"openvpn connect version of 11 characters": {
			config:  windows(map[string]interface{}{"openvpn_connect_version": []interface{}{map[string]interface{}{"version": "100.100.100", "condition": "GTE"}}}),
			wantErr: "",
		},
		"openvpn connect version over 11 characters": {
			config:  windows(map[string]interface{}{"openvpn_connect_version": []interface{}{map[string]interface{}{"version": "1000.100.100", "condition": "GTE"}}}),
			wantErr: "length",
		},
		"unknown antivirus": {
			config:  windows(map[string]interface{}{"antiviruses": []interface{}{"KASPERSKY"}}),
			wantErr: "antiviruses",
		},
		"too many custom antiviruses": {
			config:  windows(map[string]interface{}{"custom_antiviruses": []interface{}{"aa", "bb", "cc", "dd", "ee", "ff"}}),
			wantErr: "custom_antiviruses",
		},
		"too many process paths": {
			config: map[string]interface{}{"name": "x", "macos": []interface{}{map[string]interface{}{
				"allowed":   true,
				"processes": []interface{}{map[string]interface{}{"paths": []interface{}{"aaa", "bbb", "ccc", "ddd", "eee", "fff"}}},
			}}},
			wantErr: "paths",
		},
		"process path too short": {
			config: map[string]interface{}{"name": "x", "macos": []interface{}{map[string]interface{}{
				"allowed":   true,
				"processes": []interface{}{map[string]interface{}{"paths": []interface{}{"ab"}}},
			}}},
			wantErr: "paths",
		},
		"bad distribution name": {
			config: map[string]interface{}{"name": "x", "linux": []interface{}{map[string]interface{}{
				"allowed":      true,
				"distribution": []interface{}{map[string]interface{}{"name": "Ubuntu"}},
			}}},
			wantErr: "name",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			diags := resourceDevicePosture().Validate(terraform.NewResourceConfigRaw(tc.config))
			if tc.wantErr == "" {
				assert.False(t, diags.HasError(), "unexpected diagnostics: %v", diags)
				return
			}
			require.True(t, diags.HasError(), "expected a validation error")
			var messages []string
			for _, d := range diags {
				messages = append(messages, d.Summary+" "+d.Detail)
			}
			assert.Contains(t, strings.Join(messages, "\n"), tc.wantErr)
		})
	}
}

func TestUnitResourceDevicePostureValidation_TooManyDistributions(t *testing.T) {
	var distributions []interface{}
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"} {
		distributions = append(distributions, map[string]interface{}{"name": name})
	}
	diags := resourceDevicePosture().Validate(terraform.NewResourceConfigRaw(map[string]interface{}{
		"name":  "x",
		"linux": []interface{}{map[string]interface{}{"allowed": true, "distribution": distributions}},
	}))
	assert.True(t, diags.HasError())
}

func TestUnitResourceDevicePostureCustomizeDiff(t *testing.T) {
	cases := map[string]struct {
		config  map[string]interface{}
		wantErr string
	}{
		"specific volume without volume": {
			config: map[string]interface{}{"name": "x", "windows": []interface{}{map[string]interface{}{
				"allowed":         true,
				"disk_encryption": []interface{}{map[string]interface{}{"type": "SPECIFIC_VOLUME"}},
			}}},
			wantErr: "volume is required",
		},
		"full disk with volume": {
			config: map[string]interface{}{"name": "x", "windows": []interface{}{map[string]interface{}{
				"allowed":         true,
				"disk_encryption": []interface{}{map[string]interface{}{"type": "FULL_DISK", "volume": "C"}},
			}}},
			wantErr: "volume is not allowed",
		},
		"duplicate distributions": {
			config: map[string]interface{}{"name": "x", "linux": []interface{}{map[string]interface{}{
				"allowed":      true,
				"distribution": []interface{}{map[string]interface{}{"name": "ubuntu"}, map[string]interface{}{"name": "ubuntu"}},
			}}},
			wantErr: "more than once",
		},
		"valid policy": {
			config:  fullDevicePostureConfig(),
			wantErr: "",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := resourceDevicePosture().Diff(context.Background(), nil, terraform.NewResourceConfigRaw(tc.config), nil)
			if tc.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestAccCloudConnexaDevicePosture_basic(t *testing.T) {
	rn := "cloudconnexa_device_posture.test"
	groupName := "tf-acc-" + acctest.RandStringFromCharSet(10, alphabet)
	name1 := "tf-acc-" + acctest.RandStringFromCharSet(10, alphabet)
	name2 := "tf-acc-" + acctest.RandStringFromCharSet(10, alphabet)
	certificate := testAccDevicePostureCertificate(t)

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      testAccCheckCloudConnexaDevicePostureDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccCloudConnexaDevicePostureConfigFull(groupName, name1, certificate),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckCloudConnexaDevicePostureExists(rn),
					resource.TestCheckResourceAttr(rn, "name", name1),
					resource.TestCheckResourceAttr(rn, "description", "every check"),
					resource.TestCheckResourceAttr(rn, "user_groups_ids.#", "1"),
					resource.TestCheckResourceAttr(rn, "windows.0.antiviruses.#", "2"),
					resource.TestCheckResourceAttr(rn, "windows.0.custom_antiviruses.#", "1"),
					resource.TestCheckResourceAttr(rn, "windows.0.disk_encryption.0.volume", "C"),
					resource.TestCheckResourceAttr(rn, "windows.0.certificate", certificate),
					resource.TestCheckResourceAttr(rn, "macos.0.processes.0.condition", "AND"),
					resource.TestCheckResourceAttr(rn, "macos.0.processes.0.paths.#", "2"),
					resource.TestCheckResourceAttr(rn, "linux.0.distribution.#", "3"),
					resource.TestCheckResourceAttr(rn, "linux.0.distribution.0.name", "ubuntu"),
					resource.TestCheckResourceAttr(rn, "linux.0.distribution.1.name", "arch"),
					resource.TestCheckResourceAttr(rn, "linux.0.distribution.2.name", "debian"),
					resource.TestCheckResourceAttr(rn, "android.0.openvpn_connect_version.0.condition", "LTE"),
					resource.TestCheckResourceAttr(rn, "ios.0.allowed", "false"),
				),
			},
			{
				Config: testAccCloudConnexaDevicePostureConfigUpdated(groupName, name2),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckCloudConnexaDevicePostureExists(rn),
					resource.TestCheckResourceAttr(rn, "name", name2),
					resource.TestCheckResourceAttr(rn, "description", "fewer checks"),
					resource.TestCheckResourceAttr(rn, "user_groups_ids.#", "0"),
					resource.TestCheckResourceAttr(rn, "windows.0.custom_antiviruses.#", "0"),
					resource.TestCheckResourceAttr(rn, "windows.0.disk_encryption.0.type", "FULL_DISK"),
					resource.TestCheckResourceAttr(rn, "windows.0.certificate", ""),
					resource.TestCheckResourceAttr(rn, "macos.0.processes.0.condition", "OR"),
					resource.TestCheckResourceAttr(rn, "macos.0.disk_encrypted", "false"),
					resource.TestCheckResourceAttr(rn, "linux.0.kernel_version.#", "0"),
					resource.TestCheckResourceAttr(rn, "linux.0.distribution.0.name", "debian"),
					resource.TestCheckResourceAttr(rn, "android.#", "0"),
					resource.TestCheckResourceAttr(rn, "ios.0.allowed", "true"),
					testAccCheckCloudConnexaDevicePostureAndroidDisallowed(rn),
					resource.TestCheckResourceAttrPair("data.cloudconnexa_device_posture.by_name", "id", rn, "id"),
					resource.TestCheckResourceAttr("data.cloudconnexa_device_posture.by_name", "android.0.allowed", "false"),
					resource.TestCheckResourceAttr("data.cloudconnexa_device_posture.by_name", "ios.0.version.0.version", "17.2"),
				),
			},
			{
				ResourceName:      rn,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccCloudConnexaDevicePosture_importAPICreated(t *testing.T) {
	rn := "cloudconnexa_device_posture.test"
	name := "tf-acc-" + acctest.RandStringFromCharSet(10, alphabet)
	certificate := testAccDevicePostureCertificate(t)
	var id string

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		CheckDestroy:      testAccCheckCloudConnexaDevicePostureDestroy,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					c, err := cloudconnexa.NewClient(testBaseURL, os.Getenv(ClientIDEnvVar), os.Getenv(ClientSecretEnvVar))
					if err != nil {
						t.Fatalf("failed to create CloudConnexa client: %s", err)
					}
					dp := fullDevicePosture()
					dp.Name = name
					dp.UserGroupsIDs = []string{}
					dp.Windows.Certificate = certificate
					dp.MacOS.Certificate = certificate
					created, err := c.DevicePostures.Create(&dp)
					if err != nil {
						t.Fatalf("failed to create device posture through the API: %s", err)
					}
					id = created.ID
				},
				Config:             testAccCloudConnexaDevicePostureConfigMatchingAPI(name, certificate),
				ResourceName:       rn,
				ImportState:        true,
				ImportStateIdFunc:  func(*terraform.State) (string, error) { return id, nil },
				ImportStatePersist: true,
			},
			{
				Config:   testAccCloudConnexaDevicePostureConfigMatchingAPI(name, certificate),
				PlanOnly: true,
			},
		},
	})
}

func testAccCheckCloudConnexaDevicePostureExists(rn string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[rn]
		if !ok {
			return fmt.Errorf("not found: %s", rn)
		}
		if rs.Primary.ID == "" {
			return errors.New("no ID is set")
		}
		c := testAccProvider.Meta().(*cloudconnexa.Client)
		_, err := c.DevicePostures.Get(rs.Primary.ID)
		return err
	}
}

func testAccCheckCloudConnexaDevicePostureAndroidDisallowed(rn string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		c := testAccProvider.Meta().(*cloudconnexa.Client)
		dp, err := c.DevicePostures.Get(s.RootModule().Resources[rn].Primary.ID)
		if err != nil {
			return err
		}
		if dp.Android == nil || dp.Android.Allowed || dp.Android.Version != nil || dp.Android.OpenVPNConnectVersion != nil {
			return fmt.Errorf("expected the omitted android block to be stored as not allowed without checks, got %+v", dp.Android)
		}
		return nil
	}
}

func testAccCheckCloudConnexaDevicePostureDestroy(s *terraform.State) error {
	c := testAccProvider.Meta().(*cloudconnexa.Client)
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "cloudconnexa_device_posture" || rs.Primary.ID == "" {
			continue
		}
		_, err := c.DevicePostures.Get(rs.Primary.ID)
		if err == nil {
			return fmt.Errorf("device posture %s still exists after destroy", rs.Primary.ID)
		}
		if !isDevicePostureNotFoundErr(err) {
			return err
		}
	}
	return nil
}

func testAccDevicePostureCertificate(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("failed to generate key: %s", err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: "tf-acc-device-posture"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("failed to create certificate: %s", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func testAccCloudConnexaDevicePostureConfigFull(groupName, name, certificate string) string {
	return fmt.Sprintf(`
provider "cloudconnexa" {
  base_url = %q
}

resource "cloudconnexa_user_group" "test" {
  name                 = %q
  all_regions_included = true
  connect_auth         = "ON_PRIOR_AUTH"
}

resource "cloudconnexa_device_posture" "test" {
  name            = %q
  description     = "every check"
  user_groups_ids = [cloudconnexa_user_group.test.id]

  windows {
    allowed            = true
    antiviruses        = ["MICROSOFT_DEFENDER", "CORTEX_XDR"]
    custom_antiviruses = ["Trend Micro Security"]
    certificate        = %q
    version {
      version   = "10.0.19045"
      condition = "GTE"
    }
    disk_encryption {
      type   = "SPECIFIC_VOLUME"
      volume = "C"
    }
    openvpn_connect_version {
      version   = "3.5.0"
      condition = "GTE"
    }
  }

  macos {
    allowed        = true
    antiviruses    = ["SENTINEL_ONE"]
    disk_encrypted = true
    version {
      version   = "14.0"
      condition = "GTE"
    }
    openvpn_connect_version {
      version   = "3.6.1"
      condition = "EQUAL"
    }
    processes {
      paths     = ["/Applications/CrowdStrike Falcon.app", "falcond"]
      condition = "AND"
    }
  }

  linux {
    allowed = true
    kernel_version {
      version   = "6.8.0"
      condition = "GTE"
    }
    distribution {
      name = "ubuntu"
      version {
        version   = "24.04"
        condition = "GTE"
      }
    }
    distribution {
      name = "arch"
    }
    distribution {
      name = "debian"
    }
  }

  android {
    allowed = true
    version {
      version   = "13"
      condition = "GTE"
    }
    openvpn_connect_version {
      version   = "3.4"
      condition = "LTE"
    }
  }

  ios {
    allowed = false
  }
}
`, testBaseURL, groupName, name, certificate)
}

func testAccCloudConnexaDevicePostureConfigUpdated(groupName, name string) string {
	return fmt.Sprintf(`
provider "cloudconnexa" {
  base_url = %q
}

resource "cloudconnexa_user_group" "test" {
  name                 = %q
  all_regions_included = true
  connect_auth         = "ON_PRIOR_AUTH"
}

resource "cloudconnexa_device_posture" "test" {
  name        = %q
  description = "fewer checks"

  windows {
    allowed     = true
    antiviruses = ["SOPHOS"]
    disk_encryption {
      type = "FULL_DISK"
    }
  }

  macos {
    allowed = true
    processes {
      paths = ["/usr/local/bin/agent"]
    }
  }

  linux {
    allowed = true
    distribution {
      name = "debian"
      version {
        version   = "12"
        condition = "EQUAL"
      }
    }
    distribution {
      name = "ubuntu"
    }
  }

  ios {
    allowed = true
    version {
      version   = "17.2"
      condition = "GTE"
    }
    openvpn_connect_version {
      version   = "3.7.0"
      condition = "GTE"
    }
  }
}

data "cloudconnexa_device_posture" "by_name" {
  name = cloudconnexa_device_posture.test.name
}
`, testBaseURL, groupName, name)
}

func testAccCloudConnexaDevicePostureConfigMatchingAPI(name, certificate string) string {
	return fmt.Sprintf(`
provider "cloudconnexa" {
  base_url = %q
}

resource "cloudconnexa_device_posture" "test" {
  name        = %q
  description = "all checks"

  windows {
    allowed            = true
    antiviruses        = ["MICROSOFT_DEFENDER", "CORTEX_XDR"]
    custom_antiviruses = ["Trend Micro Security"]
    certificate        = %q
    version {
      version   = "10.0.19045"
      condition = "GTE"
    }
    disk_encryption {
      type   = "SPECIFIC_VOLUME"
      volume = "C"
    }
    openvpn_connect_version {
      version   = "3.5.0"
      condition = "GTE"
    }
  }

  macos {
    allowed        = true
    antiviruses    = ["SENTINEL_ONE"]
    disk_encrypted = true
    certificate    = %q
    version {
      version   = "14.0"
      condition = "GTE"
    }
    openvpn_connect_version {
      version   = "3.6.1"
      condition = "EQUAL"
    }
    processes {
      paths     = ["/Applications/CrowdStrike Falcon.app", "falcond"]
      condition = "AND"
    }
  }

  linux {
    allowed = true
    kernel_version {
      version   = "6.8.0"
      condition = "GTE"
    }
    distribution {
      name = "ubuntu"
      version {
        version   = "24.04"
        condition = "GTE"
      }
    }
    distribution {
      name = "arch"
    }
  }

  android {
    allowed = true
    version {
      version   = "13"
      condition = "GTE"
    }
    openvpn_connect_version {
      version   = "3.4"
      condition = "LTE"
    }
  }
}
`, testBaseURL, name, certificate, certificate)
}
