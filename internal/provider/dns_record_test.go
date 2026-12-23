package provider

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func expectDNSRecords(t *testing.T, fake *fakeapi.Server, zone string, want ...string) resource.TestCheckFunc {
	t.Helper()
	return func(*terraform.State) error {
		slices.Sort(want)
		if got := fake.DNSRecords(zone); !slices.Equal(got, want) {
			return fmt.Errorf("zone %s holds %q, want %q", zone, got, want)
		}
		return nil
	}
}

func TestDNSRecordResource(t *testing.T) {
	for _, respelled := range []bool{false, true} {
		t.Run(fmt.Sprintf("respelled=%t", respelled), func(t *testing.T) { testDNSRecordResource(t, respelled) })
	}
}

func testDNSRecordResource(t *testing.T, respelled bool) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	fake.AddDNSZone("example.com")
	fake.AddDNSZone("example.org")
	for i := range 3 {
		fake.AddDNSRecord("example.com", fmt.Sprintf("other%d.example.com", i), "A", "192.0.2.1")
	}
	if respelled {
		fake.RespellDNS()
	}
	const address = "contabo_dns_record.it"
	config := func(body string) string {
		return against(fake) + "resource \"contabo_dns_record\" \"it\" {\n" + body + "\n}"
	}
	var id string
	rememberID := func(s *terraform.State) error {
		id = s.RootModule().Resources[address].Primary.Attributes["id"]
		return nil
	}
	sameID := func(s *terraform.State) error {
		if got := s.RootModule().Resources[address].Primary.Attributes["id"]; got != id {
			return fmt.Errorf("record was replaced: id %s, was %s", got, id)
		}
		return nil
	}
	importID := func(s *terraform.State) (string, error) {
		return "example.com/" + s.RootModule().Resources[address].Primary.Attributes["id"], nil
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config(`
  zone_name = "example.com"
  name      = "_sip._tcp"
  type      = "SRV"
  ttl       = 2147483647
  prio      = 10
  weight    = 5
  port      = 5060
  data      = "sip.example.com"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					rememberID,
					resource.TestCheckResourceAttr(address, "name", "_sip._tcp"),
					resource.TestCheckResourceAttr(address, "type", "SRV"),
					resource.TestCheckResourceAttr(address, "ttl", "2147483647"),
					resource.TestCheckResourceAttr(address, "prio", "10"),
					resource.TestCheckResourceAttr(address, "weight", "5"),
					resource.TestCheckResourceAttr(address, "port", "5060"),
					resource.TestCheckResourceAttr(address, "flag", "0"),
					resource.TestCheckResourceAttr(address, "tag", ""),
					resource.TestCheckResourceAttr(address, "data", "sip.example.com"),
					resource.TestCheckResourceAttr(address, "tenant_id", "DE"),
					resource.TestCheckResourceAttr(address, "customer_id", "54321"),
				),
			},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateIdFunc: importID,
				ImportStateVerify: true,
				// Comes back in Contabo's spelling, which one cannot know
				// is not the user's.
				ImportStateVerifyIgnore: []string{"name", "data"},
			},
			{
				// Another type in place clears the fields of the old one.
				Config: config(`
  zone_name = "example.com"
  name      = "_sip._tcp"
  type      = "TXT"
  data      = "v=spf1 -all"`),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID,
					resource.TestCheckResourceAttr(address, "ttl", "86400"),
					resource.TestCheckResourceAttr(address, "port", "0"),
					resource.TestCheckResourceAttr(address, "data", "v=spf1 -all"),
				),
			},
			{
				// The same record spelled differently is no change.
				Config: config(`
  zone_name = "example.com"
  name      = "_sip._tcp.example.com"
  type      = "TXT"
  data      = "\"v=spf1\" \" -all\""`),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionNoop),
			},
			{
				Config: config(`
  zone_name = "example.com"
  type      = "CAA"
  flag      = 128
  tag       = "issue"
  data      = "letsencrypt.org"`),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					rememberID,
					resource.TestCheckNoResourceAttr(address, "name"),
					resource.TestCheckResourceAttr(address, "flag", "128"),
					resource.TestCheckResourceAttr(address, "tag", "issue"),
				),
			},
			{
				ResourceName:      address,
				ImportState:       true,
				ImportStateIdFunc: importID,
				ImportStateVerify: true,
			},
			{
				PreConfig: func() {
					n, _ := strconv.ParseInt(id, 10, 64)
					fake.RemoveDNSRecord("example.com", n)
				},
				Config: config(`
  zone_name = "example.com"
  type      = "MX"
  prio      = 10
  data      = "mail.example.com."`),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionCreate),
				Check:            resource.TestCheckResourceAttr(address, "data", "mail.example.com."),
			},
			{
				Config: config(`
  zone_name = "example.org"
  type      = "MX"
  prio      = 10
  data      = "mail.example.com."`),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionReplace),
			},
			{
				// With its zone gone, the record is gone as well.
				PreConfig: func() { fake.RemoveDNSZone("example.org") },
				Config: config(`
  zone_name = "example.com"
  name      = "www"
  type      = "AAAA"
  data      = "2001:db8::1"`),
				ConfigPlanChecks: plannedDNS(address, plancheck.ResourceActionCreate),
			},
		},
	})
	if err := expectDNSRecords(t, fake, "example.com",
		"other0.example.com A 192.0.2.1", "other1.example.com A 192.0.2.1", "other2.example.com A 192.0.2.1")(nil); err != nil {
		t.Error(err)
	}
}

func TestDNSRecordImportKeepsAPlanEmpty(t *testing.T) {
	fake := fakeapi.New(t)
	fake.AddDNSZone("example.com")
	id := fake.AddDNSRecord("example.com", "www.example.com", "CNAME", "web.example.com")
	fake.RespellDNS()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + fmt.Sprintf(`
import {
  to = contabo_dns_record.www
  id = "example.com/%d"
}
resource "contabo_dns_record" "www" {
  zone_name = "example.com"
  name      = "www.example.com"
  type      = "CNAME"
  data      = "web.example.com"
}`, id),
			ConfigPlanChecks: plannedDNS("contabo_dns_record.www", plancheck.ResourceActionNoop),
		}},
	})
	if n := fake.Calls()["updateDnsZoneRecord"]; n != 0 {
		t.Errorf("updateDnsZoneRecord called %d times for an unchanged record", n)
	}
}

func TestDNSRecordRejectsWhatDoesNotFitBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	var steps []resource.TestStep
	for body, problem := range map[string]string{
		`type = "NS", data = "ns.example.com"`:                   `value must be one of`,
		`type = "A", data = "2001:db8::1"`:                       `Not an IPv4 address`,
		`type = "AAAA", data = "192.0.2.1"`:                      `Not an IPv6 address`,
		`type = "A", data = "192.0.2.1", prio = 5`:               `prio has a meaning only`,
		`type = "TXT", data = "x", tag = "issue"`:                `tag has a meaning only`,
		`type = "SRV", data = "sip.example.com"`:                 `Port missing`,
		`type = "CAA", data = "letsencrypt.org"`:                 `Tag missing`,
		`type = "A", data = "192.0.2.1", name = "@"`:             `none of`,
		`type = "A", data = "192.0.2.1", ttl = 0`:                `between 1 and`,
		`type = "A", data = "192.0.2.1", ttl = 2147483648`:       `between 1 and`,
		`type = "CNAME", data = "a.example.com", weight = 70000`: `between 0 and`,
	} {
		steps = append(steps, resource.TestStep{
			Config: against(fake) + `
resource "contabo_dns_records" "it" {
  zone_name = "example.com"
  records   = { one = { ` + body + ` } }
}`,
			ExpectError: regexp.MustCompile(problem),
		})
	}
	steps = append(steps, resource.TestStep{
		Config: against(fake) + `
resource "contabo_dns_record" "it" {
  zone_name = "example.com"
  type      = "SRV"
  data      = "sip.example.com"
}`,
		ExpectError: regexp.MustCompile(`Port missing`),
	})
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: steps})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestDNSRecordsDataSource(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	fake.AddDNSZone("example.com")
	fake.AddDNSRecord("example.com", "example.com", "NS", "ns1.contabo.net")
	fake.AddDNSRecord("example.com", "example.com", "MX", "mail.example.com")
	fake.AddDNSRecord("example.com", "www.example.com", "A", "192.0.2.1")
	fake.AddDNSRecord("example.com", "web.example.com", "A", "192.0.2.2")
	last := fake.AddDNSRecord("example.com", "db.example.com", "A", "192.0.2.3")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + `
data "contabo_dns_records" "all" { zone_name = "example.com" }
data "contabo_dns_records" "mx" {
  zone_name = "example.com"
  search    = "MX"
}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.contabo_dns_records.all", "records.#", "5"),
				resource.TestCheckResourceAttr("data.contabo_dns_records.all", "records.0.name", "example.com"),
				resource.TestCheckResourceAttr("data.contabo_dns_records.all", "records.4.id", strconv.FormatInt(last, 10)),
				resource.TestCheckResourceAttr("data.contabo_dns_records.all", "records.4.data", "192.0.2.3"),
				resource.TestCheckResourceAttr("data.contabo_dns_records.mx", "records.#", "1"),
				resource.TestCheckResourceAttr("data.contabo_dns_records.mx", "records.0.customer_id", "54321"),
			),
		}},
	})
}

func TestDNSSpellings(t *testing.T) {
	names := []struct {
		a, b string
		same bool
	}{
		{"www", "www.example.com", true},
		{"www", "WWW.example.com.", true},
		{"", "example.com", true},
		{"", "@", true},
		{"www", "web", false},
		{"www.example.com", "www.example.com.example.com", false},
		{"notexample.com", "example.com", false},
	}
	for _, c := range names {
		if got := sameRecordName("example.com", c.a, c.b); got != c.same {
			t.Errorf("names %q and %q: same is %t, want %t", c.a, c.b, got, c.same)
		}
	}
	data := []struct {
		recordType, a, b string
		same             bool
	}{
		{"TXT", `v=spf1 -all`, `"v=spf1 -all"`, true},
		{"TXT", `abcdef`, `"abc" "def"`, true},
		{"TXT", `say "hi"`, `"say \"hi\""`, true},
		{"TXT", `abc`, `ABC`, false},
		{"TXT", `"abc`, `abc`, false},
		{"CNAME", `web.example.com`, `Web.example.com.`, true},
		{"CNAME", `web`, `web.example.com`, false},
		{"AAAA", `2001:db8::1`, `2001:0db8:0:0:0:0:0:1`, true},
		{"A", `192.0.2.1`, `192.0.2.2`, false},
	}
	for _, c := range data {
		if got := sameRecordData(c.recordType, c.a, c.b); got != c.same {
			t.Errorf("%s data %q and %q: same is %t, want %t", c.recordType, c.a, c.b, got, c.same)
		}
	}
}
