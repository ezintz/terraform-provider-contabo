package provider

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

// inconclusiveStatuses are neither a success nor a refusal. Without an address, a
// 303 leaves nothing to fetch and a 307 nowhere to send the change.
var inconclusiveStatuses = []int{http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect}

// Several resources do more than fail when it is open whether Contabo made a
// change. The client reports an answer that says neither yes nor no as an error, and
// that error must not make them take the answer for a refusal.
func TestAnInconclusiveAnswerIsNotTakenForARefusal(t *testing.T) {
	says := func(pattern string) *regexp.Regexp { return regexp.MustCompile(`(?s)` + pattern) }
	const domain = "contabo_domain.main"
	nameserver := func(fake *fakeapi.Server, address string) string {
		return domainConfig(fake, "example.com", "handle-1", fmt.Sprintf(
			"\n  nameservers = [{ hostname = \"ns1.example.com\", ip_v4 = [%q] }, { hostname = \"ns2.contabo.net\" }]", address))
	}
	records := func(fake *fakeapi.Server, more string) string {
		return against(fake) + asResource("contabo_dns_records", fmt.Sprintf(`
  zone_name = "example.com"
  records = {
    host = { name = "mail", type = "A", data = "192.0.2.10" }
    %s
  }`, more))
	}
	const spf = `spf = { type = "TXT", data = "v=spf1 -all" }`

	for name, steps := range map[string]func(fake *fakeapi.Server, status int) []resource.TestStep{
		"server ordered": func(fake *fakeapi.Server, status int) []resource.TestStep {
			fake.Misreport("createInstance", status)
			return []resource.TestStep{{Config: instanceConfig(fake, ""), Check: called(fake, "createInstance", 1)}, {Config: instanceConfig(fake, ""), PlanOnly: true}}
		},
		"server installed again": func(fake *fakeapi.Server, status int) []resource.TestStep {
			return []resource.TestStep{
				{Config: instanceConfig(fake, `user_data = "one"`)},
				{
					PreConfig: func() { fake.Misanswer("reinstallInstance", status) }, Config: instanceConfig(fake, `user_data = "two"`),
					ExpectError: says(`installation\s+may\s+have\s+started\s+all\s+the\s+same`),
				},
			}
		},
		"server installed again, then applied again": func(fake *fakeapi.Server, status int) []resource.TestStep {
			fake.HideReinstallations()
			return []resource.TestStep{
				{Config: instanceConfig(fake, `user_data = "one"`)},
				{PreConfig: func() { fake.Misreport("reinstallInstance", status) }, Config: instanceConfig(fake, `user_data = "two"`), ExpectError: says(fmt.Sprint(status))},
				{PreConfig: func() { fake.Accept() }, Config: instanceConfig(fake, `user_data = "two"`), ExpectError: refused},
				{Config: instanceConfig(fake, `user_data = "one"`), PlanOnly: true, Check: called(fake, "reinstallInstance", 1)},
			}
		},
		"server cancelled": func(fake *fakeapi.Server, status int) []resource.TestStep {
			return []resource.TestStep{
				{Config: instanceConfig(fake, "")},
				{PreConfig: func() { fake.Misreport("cancelInstance", status) }, Config: against(fake), Check: called(fake, "cancelInstance", 1)},
			}
		},
		"object storage ordered": func(fake *fakeapi.Server, status int) []resource.TestStep {
			fake.Misreport("createObjectStorage", status)
			return []resource.TestStep{{
				Config:      objectStorageConfig(fake, "EU", "0.25", ""),
				ExpectError: says(`may\s+have\s+accepted\s+the\s+order\s+all\s+the\s+same`),
			}}
		},
		"object storage cancelled": func(fake *fakeapi.Server, status int) []resource.TestStep {
			return []resource.TestStep{
				{Config: objectStorageConfig(fake, "EU", "0.25", "")},
				{PreConfig: func() { fake.Misreport("CancelObjectStorage", status) }, Config: against(fake)},
			}
		},
		"client secret": func(fake *fakeapi.Server, status int) []resource.TestStep {
			fake.Misreport("generateClientSecret", status)
			return []resource.TestStep{{
				Config:      against(fake) + asResource("contabo_user_client_secret", ""),
				ExpectError: says(`may\s+have\s+replaced\s+the\s+secret\s+all\s+the\s+same`),
			}}
		},
		"secret": func(fake *fakeapi.Server, status int) []resource.TestStep {
			config := func(value string) string {
				return against(fake) + asResource("contabo_secret", fmt.Sprintf("\n  name  = \"root\"\n  type  = \"password\"\n  value = %q", value))
			}
			return []resource.TestStep{
				{Config: config("First-passw0rd")},
				{PreConfig: func() { fake.Misanswer("updateSecret", status) }, Config: config("Second-passw0rd"), ExpectError: says(`Could\s+not\s+change\s+the\s+secret`)},
				{
					PreConfig: func() { fake.Accept() }, Config: config("Second-passw0rd"),
					ConfigPlanChecks: planned("contabo_secret.it", plancheck.ResourceActionUpdate),
					Check:            secretHeld(fake, "contabo_secret.it", "Second-passw0rd"),
				},
			}
		},
		"domain ordered": func(fake *fakeapi.Server, status int) []resource.TestStep {
			fake.Misreport("orderDomain", status)
			return []resource.TestStep{
				{Config: nameserver(fake, "192.0.2.1"), Check: called(fake, "orderDomain", 1)},
				{Config: nameserver(fake, "192.0.2.1"), PlanOnly: true},
			}
		},
		"domain never ordered": func(fake *fakeapi.Server, status int) []resource.TestStep {
			fake.Misanswer("orderDomain", status)
			config := domainConfig(fake, "example.com", "handle-1", `timeouts { create = "100ms" }`)
			return []resource.TestStep{
				{Config: config, ExpectNonEmptyPlan: true},
				{
					PreConfig: func() { fake.Accept() }, Config: config,
					ConfigPlanChecks: domainAction(domain, plancheck.ResourceActionCreate), Check: called(fake, "orderDomain", 2),
				},
			}
		},
		"name servers changed, then taken back": func(fake *fakeapi.Server, status int) []resource.TestStep {
			return []resource.TestStep{
				{Config: nameserver(fake, "192.0.2.1")},
				{
					PreConfig: func() { fake.Misreport("updateDomain", status) }, Config: nameserver(fake, "192.0.2.2"),
					ExpectError: says(fmt.Sprintf(`Could not change the domain.*%d`, status)),
				},
				{
					PreConfig: func() { fake.Accept() }, Config: nameserver(fake, "192.0.2.1"),
					ConfigPlanChecks: domainAction(domain, plancheck.ResourceActionUpdate), Check: called(fake, "updateDomain", 2),
				},
			}
		},
		"DNS records removed": func(fake *fakeapi.Server, status int) []resource.TestStep {
			fake.AddDNSZone("example.com")
			return []resource.TestStep{
				{Config: records(fake, spf)},
				{
					PreConfig: func() { fake.Misreport("bulkDeleteDnsZoneRecords", status) }, Config: records(fake, ""),
					Check: called(fake, "bulkDeleteDnsZoneRecords", 1),
				},
				{PreConfig: func() { fake.Accept() }, Config: records(fake, ""), PlanOnly: true},
			}
		},
		"DNS records not removed": func(fake *fakeapi.Server, status int) []resource.TestStep {
			fake.AddDNSZone("example.com")
			return []resource.TestStep{
				{Config: records(fake, spf)},
				{
					PreConfig: func() { fake.Misanswer("bulkDeleteDnsZoneRecords", status) }, Config: records(fake, ""),
					ExpectError: says(fmt.Sprintf(`left\s+these\s+records.*spf.*%d`, status)),
				},
				{
					PreConfig: func() { fake.Accept() }, Config: records(fake, ""),
					ConfigPlanChecks: planned("contabo_dns_records.it", plancheck.ResourceActionUpdate),
					Check:            called(fake, "bulkDeleteDnsZoneRecords", 2),
				},
			}
		},
		"check cancelled": func(fake *fakeapi.Server, status int) []resource.TestStep {
			return cancelledRun(fake, "check", "cancelExtCheck", status)
		},
		"check collection cancelled": func(fake *fakeapi.Server, status int) []resource.TestStep {
			return cancelledRun(fake, "check_collection", "cancelExtCheckCollection", status)
		},
		"remedy cancelled": func(fake *fakeapi.Server, status int) []resource.TestStep {
			return cancelledRun(fake, "remedy", "cancelExtRemedy", status)
		},
	} {
		for _, status := range inconclusiveStatuses {
			t.Run(fmt.Sprintf("%s/%d", name, status), func(t *testing.T) {
				t.Parallel()
				fake := fakeapi.New(t)
				resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: steps(fake, status)})
			})
		}
	}
}

func cancelledRun(fake *fakeapi.Server, object, operation string, status int) []resource.TestStep {
	template := fake.AddCheckCollectionTemplate("all")
	fake.StallRuns(true)
	return []resource.TestStep{
		{Config: runConfig(fake, object, template, `timeouts { create = "100ms" }`), ExpectError: regexp.MustCompile(`still\s+not\s+done`)},
		{PreConfig: func() { fake.Misreport(operation, status) }, Config: against(fake), Check: called(fake, operation, 1)},
	}
}

// What the address named by a 303 answers is no refusal of the change either,
// whatever its status.
func TestNameServersAreDoubtedWhenTheirResultCannotBeFetched(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusForbidden, http.StatusNotFound} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			fake := fakeapi.New(t)
			target, err := url.Parse(fake.URL)
			if err != nil {
				t.Fatal(err)
			}
			proxy, straying := httputil.NewSingleHostReverseProxy(target), false
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/result":
					w.Header().Set("Content-Type", "text/html")
					w.WriteHeader(status)
				case straying && r.Method == http.MethodPatch:
					proxy.ServeHTTP(httptest.NewRecorder(), r)
					w.Header().Set("Location", "/result")
					w.WriteHeader(http.StatusSeeOther)
				default:
					proxy.ServeHTTP(w, r)
				}
			}))
			t.Cleanup(gateway.Close)
			fake.URL = gateway.URL
			config := func(address string) string {
				return domainConfig(fake, "example.com", "handle-1", fmt.Sprintf(
					"\n  nameservers = [{ hostname = \"ns1.example.com\", ip_v4 = [%q] }, { hostname = \"ns2.contabo.net\" }]", address))
			}
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{
					{Config: config("192.0.2.1")},
					{PreConfig: func() { straying = true }, Config: config("192.0.2.2"), ExpectError: regexp.MustCompile(`303 See Other`)},
					{
						PreConfig: func() { straying = false }, Config: config("192.0.2.1"),
						ConfigPlanChecks: domainAction("contabo_domain.main", plancheck.ResourceActionUpdate),
					},
				},
			})
		})
	}
}

// Nobody has compared the statuses in the description with the real API.
func TestEveryChangeCountsWithAnotherSuccessThanTheDocumentedOne(t *testing.T) {
	for _, key := range slices.Sorted(maps.Keys(refusalCases)) {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			c := refusalCases[key]
			fake := fakeapi.New(t)
			fake.RestateChanges()
			arguments := c.arguments
			if arguments == nil {
				arguments = resourceConfigs[key]
			}
			config := against(fake) + asResource(key, arguments(fake))
			steps := []resource.TestStep{{Config: config}, {Config: config, PlanOnly: true}}
			for _, u := range c.updates {
				changed := strings.Replace(config, u.from, u.to, 1)
				steps = append(steps, resource.TestStep{Config: changed}, resource.TestStep{Config: changed, PlanOnly: true}, resource.TestStep{Config: config})
			}
			if c.remove.operation != "" {
				before := 0
				steps[len(steps)-1].Check = func(*terraform.State) error { before = fake.Calls()[c.remove.operation]; return nil }
				steps = append(steps, resource.TestStep{Config: against(fake), Check: func(s *terraform.State) error {
					if len(s.RootModule().Resources) != 0 || fake.Calls()[c.remove.operation] == before {
						return fmt.Errorf("not removed: %v", s.RootModule().Resources)
					}
					return nil
				}})
			}
			resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: steps})
		})
	}
}

// createdWithoutAnswer are the resources that need nothing from the answer to
// their creation, because they are read or known by what the configuration says. A
// server is looked for in the audit log.
var createdWithoutAnswer = []string{
	"contabo_account_default", "contabo_dns_zone", "contabo_domain", "contabo_domain_dnssec", "contabo_domain_transfer_out",
	"contabo_firewall_assignment", "contabo_instance", "contabo_instance_password_reset", "contabo_instance_rescue", "contabo_instance_restart",
	"contabo_private_network_assignment", "contabo_ptr_record", "contabo_snapshot_rollback", "contabo_tag_assignment",
	"contabo_user_email_change_request", "contabo_user_email_verification", "contabo_user_password_reset",
	"contabo_user_recovery_codes_reset", "contabo_vip_assignment",
}

func TestACreationAnsweredWithAPageIsNeitherRecordedNorHidden(t *testing.T) {
	for _, key := range slices.Sorted(maps.Keys(refusalCases)) {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			c := refusalCases[key]
			fake := fakeapi.New(t)
			arguments := c.arguments
			if arguments == nil {
				arguments = resourceConfigs[key]
			}
			config := against(fake) + asResource(key, arguments(fake))
			typeName, _, _ := strings.Cut(key, "/")
			fake.AnswerPage(c.create.operation, http.StatusOK)
			steps := []resource.TestStep{{Config: config}, {Config: config, PlanOnly: true}}
			if !slices.Contains(createdWithoutAnswer, typeName) {
				steps = []resource.TestStep{
					{Config: config, ExpectError: regexp.MustCompile(`(?s)200\s+OK.*may\s+have\s+been\s+made`)},
					{Config: against(fake), Check: func(s *terraform.State) error {
						if n := len(s.RootModule().Resources); n != 0 {
							return fmt.Errorf("%d resources in the state", n)
						}
						return nil
					}},
				}
			}
			resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: steps})
		})
	}
}

// Contabo does not report these values, so a page that takes the place of its
// answer must not make them count as set.
func TestAValueContaboDoesNotReportIsDoubtedAfterAPage(t *testing.T) {
	t.Run("secret", func(t *testing.T) {
		fake := fakeapi.New(t)
		config := func(value string) string {
			return against(fake) + asResource("contabo_secret", fmt.Sprintf("\n  name  = \"root\"\n  type  = \"password\"\n  value = %q", value))
		}
		resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: []resource.TestStep{
			{Config: config("First-passw0rd")},
			{PreConfig: func() { fake.AnswerPage("updateSecret", 200) }, Config: config("Second-passw0rd"), ExpectError: regexp.MustCompile(`200\s+OK`)},
			{PreConfig: func() { fake.Accept() }, Config: config("Second-passw0rd"), ConfigPlanChecks: planned("contabo_secret.it", plancheck.ResourceActionUpdate)},
		}})
	})
	t.Run("name server", func(t *testing.T) {
		fake := fakeapi.New(t)
		config := func(address string) string {
			return domainConfig(fake, "example.com", "handle-1", fmt.Sprintf(
				"\n  nameservers = [{ hostname = \"ns1.example.com\", ip_v4 = [%q] }, { hostname = \"ns2.contabo.net\" }]", address))
		}
		resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: []resource.TestStep{
			{Config: config("192.0.2.1")},
			{PreConfig: func() { fake.AnswerPage("updateDomain", 200) }, Config: config("192.0.2.2"), ExpectError: regexp.MustCompile(`200\s+OK`)},
			{PreConfig: func() { fake.Accept() }, Config: config("192.0.2.1"), ConfigPlanChecks: domainAction("contabo_domain.main", plancheck.ResourceActionUpdate)},
		}})
	})
	t.Run("user data", func(t *testing.T) {
		fake := fakeapi.New(t)
		fake.HideReinstallations()
		installs(t, fake, 1,
			resource.TestStep{Config: instanceConfig(fake, `user_data = "one"`)},
			resource.TestStep{
				PreConfig: func() { fake.AnswerPage("reinstallInstance", 200) }, Config: instanceConfig(fake, `user_data = "two"`),
				ExpectError: regexp.MustCompile(`200\s+OK`),
			},
			resource.TestStep{PreConfig: func() { fake.Accept() }, Config: instanceConfig(fake, `user_data = "two"`), ExpectError: refused},
		)
	})
}

// The identifier can be in an answer that is JSON but cannot be decoded.
func TestAnUndecodableAnswerSaysThatTheChangeMayHaveBeenMade(t *testing.T) {
	var diags diag.Diagnostics
	apiFailure(&diags, "create the tag", json.Unmarshal([]byte(`{"a":"b"}`), &struct{ A int }{}))
	if text := diags[0].Detail(); !strings.Contains(text, "2xx") || !strings.Contains(text, "may have been made") {
		t.Error(text)
	}
}
