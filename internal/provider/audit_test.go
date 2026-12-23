package provider

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

// auditPaths says where each audit log is read from, which the provider
// itself never needs to know because the generated client does.
var auditPaths = map[string]string{
	"contabo_image_audits":           "/v1/compute/images/audits",
	"contabo_instance_action_audits": "/v1/compute/instances/actions/audits",
	"contabo_instance_audits":        "/v1/compute/instances/audits",
	"contabo_snapshot_audits":        "/v1/compute/snapshots/audits",
	"contabo_dns_record_audits":      "/v1/dns/records/audits",
	"contabo_dns_zone_audits":        "/v1/dns/zones/audits",
	"contabo_domain_audits":          "/v1/domains/audits",
	"contabo_domain_handle_audits":   "/v1/domains/handles/audits",
	"contabo_firewall_audits":        "/v1/firewalls/audits",
	"contabo_object_storage_audits":  "/v1/object-storages/audits",
	"contabo_private_network_audits": "/v1/private-networks/audits",
	"contabo_role_audits":            "/v1/roles/audits",
	"contabo_secret_audits":          "/v1/secrets/audits",
	"contabo_tag_assignment_audits":  "/v1/tags/assignments/audits",
	"contabo_tag_audits":             "/v1/tags/audits",
	"contabo_user_audits":            "/v1/users/audits",
	"contabo_vip_audits":             "/v1/vips/audits",
}

// TestAuditLogs reads every audit log three ways: whole, narrowed down to one
// object, and narrowed down to a day on which nothing happened.
func TestAuditLogs(t *testing.T) {
	if len(auditLogs) != len(auditPaths) {
		t.Fatalf("%d audit logs but %d paths to test them with", len(auditLogs), len(auditPaths))
	}
	for _, log := range auditLogs {
		t.Run(log.typeName, func(t *testing.T) {
			path, ok := auditPaths[log.typeName]
			if !ok {
				t.Fatalf("no path known for %s", log.typeName)
			}
			fake := fakeapi.New(t)
			fake.MaxPageSize = 2

			// Three entries about one object and one about another. A
			// subject is a number or a text, depending on the log.
			about := func(n int) map[string]any {
				fields := map[string]any{}
				for _, subject := range log.subjects {
					if subject.number {
						fields[subject.field] = 100 + n
					} else {
						fields[subject.field] = fmt.Sprintf("object-%d", n)
					}
				}
				return fields
			}
			// A tag is put on an object or taken off it, never changed there,
			// so that one log has no UPDATED.
			second := "UPDATED"
			if log.typeName == "contabo_tag_assignment_audits" {
				second = "CREATED"
			}
			fake.AddAudit(path, "CREATED", about(1), map[string]any{"new": map[string]any{"name": "first"}})
			fake.AddAudit(path, second, about(1), map[string]any{"prev": map[string]any{"name": "first"}, "new": map[string]any{"name": "second"}})
			fake.AddAudit(path, "CREATED", about(2), nil)
			fake.AddAudit(path, "DELETED", about(1), nil)

			var filter, checkAttribute, checkValue string
			for _, subject := range log.subjects {
				if !subject.filter {
					continue
				}
				checkAttribute = subject.attribute
				if subject.number {
					filter, checkValue = fmt.Sprintf("%s = 101", subject.attribute), "101"
				} else {
					filter, checkValue = fmt.Sprintf("%s = %q", subject.attribute, "object-1"), "object-1"
				}
				break
			}
			if filter == "" {
				t.Fatalf("%s cannot be narrowed down to one object", log.typeName)
			}

			all, one, none := "data."+log.typeName+".all", "data."+log.typeName+".one", "data."+log.typeName+".none"
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{{
					Config: against(fake) + strings.NewReplacer("TYPE", log.typeName, "FILTER", filter).Replace(`
data "TYPE" "all" {}
data "TYPE" "one" {
  FILTER
}
data "TYPE" "none" {
  start_date = "2026-12-02"
  end_date   = "2026-12-31"
}
output "renamed_to" {
  value = jsondecode(data.TYPE.one.entries[1].changes).new.name
}`),
					Check: resource.ComposeAggregateTestCheckFunc(
						resource.TestCheckResourceAttr(all, "entries.#", "4"),
						resource.TestCheckResourceAttr(one, "entries.#", "3"),
						resource.TestCheckResourceAttr(one, "entries.0.action", "CREATED"),
						resource.TestCheckResourceAttr(one, "entries.2.action", "DELETED"),
						resource.TestCheckResourceAttr(one, "entries.0."+checkAttribute, checkValue),
						resource.TestCheckResourceAttr(one, checkAttribute, checkValue),
						resource.TestCheckResourceAttr(one, "entries.0.username", fakeapi.APIUser),
						resource.TestCheckResourceAttr(one, "entries.0.timestamp", "2026-12-01T09:30:00.000Z"),
						resource.TestCheckResourceAttrSet(one, "entries.0.id"),
						resource.TestCheckResourceAttrSet(one, "entries.0.request_id"),
						resource.TestCheckNoResourceAttr(one, "entries.2.changes"),
						resource.TestCheckOutput("renamed_to", "second"),
						resource.TestCheckResourceAttr(none, "entries.#", "0"),
					),
				}},
			})
		})
	}
}
