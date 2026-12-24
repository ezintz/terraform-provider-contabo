package provider

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

// resourceConfigs has the arguments of one resource of every type, with every
// argument set that can be. What excludes each other, such as a secret that is
// stored and one that is not, is in variants named "<type>/<variant>". The
// functions put into the stand-in what the resource needs to exist already.
var resourceConfigs = map[string]func(fake *fakeapi.Server) string{
	"contabo_account_default": func(fake *fakeapi.Server) string {
		fake.AddAccount("INT", "222", "two@example.com")
		return `
  tenant_id   = "INT"
  customer_id = "222"`
	},
	"contabo_check": func(*fakeapi.Server) string {
		return `
  object_type         = "vserver"
  object_id           = "4711"
  check_template_id   = 12
  check_collection_id = 34
  triggers            = { run = "1" }
  timeouts { create = "5m" }`
	},
	"contabo_check_collection": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  object_type                  = "vserver"
  object_id                    = "4711"
  check_collection_template_id = %d
  triggers                     = { run = "1" }
  timeouts { create = "5m" }`, fake.AddCheckCollectionTemplate("all"))
	},
	"contabo_dns_record": func(fake *fakeapi.Server) string {
		fake.AddDNSZone("example.com")
		return `
  zone_name = "example.com"
  name      = "_imaps._tcp"
  type      = "SRV"
  ttl       = 600
  prio      = 5
  weight    = 1
  port      = 993
  data      = "mail.example.com"`
	},
	"contabo_dns_record/caa": func(fake *fakeapi.Server) string {
		fake.AddDNSZone("example.com")
		return `
  zone_name = "example.com"
  type      = "CAA"
  flag      = 128
  tag       = "issue"
  data      = "letsencrypt.org"`
	},
	"contabo_dns_records": func(fake *fakeapi.Server) string {
		fake.RespellDNS()
		fake.AddDNSZone("example.com")
		return `
  zone_name = "example.com"
  records = {
    host  = { name = "mail", type = "A", data = "192.0.2.10", ttl = 300 }
    six   = { name = "mail", type = "AAAA", data = "2001:db8::10" }
    alias = { name = "imap", type = "CNAME", data = "mail.example.com" }
    mx    = { type = "MX", prio = 10, data = "mail.example.com" }
    spf   = { type = "TXT", data = "v=spf1 mx -all" }
    imaps = { name = "_imaps._tcp", type = "SRV", prio = 0, weight = 1, port = 993, data = "mail.example.com" }
    caa   = { type = "CAA", flag = 0, tag = "issue", data = "letsencrypt.org" }
  }`
	},
	"contabo_dns_zone": func(*fakeapi.Server) string {
		return `
  zone_name = "example.com"`
	},
	"contabo_domain": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  domain        = "example.com"
  handles       = { owner = %[1]q, admin = %[1]q, tech = %[1]q, zone = %[1]q }
  nameservers   = [
    { hostname = "ns1.example.com", ip_v4 = ["192.0.2.1"], ip_v6 = ["2001:db8::1"] },
    { hostname = "ns2.contabo.net" },
  ]
  resource_type         = "instance"
  resource_id           = "1234"
  cancelled             = false
  cancel_reason         = "Other"
  cancel_reason_text    = "Moving on"
  requested_cancel_date = "2027-06-30T00:00:00Z"
  timeouts { create = "5m" }`, fake.AddDomainHandle("Jane", "Doe"))
	},
	"contabo_domain/transferred_with_stored_code": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  domain      = "example.com"
  auth_code   = "SECRET-1"
  handles     = { owner = %[1]q, admin = %[1]q, tech = %[1]q, zone = %[1]q }
  nameservers = [{ hostname = "ns1.contabo.net" }, { hostname = "ns2.contabo.net" }]`, fake.AddDomainHandle("Jane", "Doe"))
	},
	"contabo_domain/transferred_with_write_only_code": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  domain       = "example.com"
  auth_code_wo = "SECRET-1"
  handles      = { owner = %[1]q, admin = %[1]q, tech = %[1]q, zone = %[1]q }
  nameservers  = [{ hostname = "ns1.contabo.net" }, { hostname = "ns2.contabo.net" }]`, fake.AddDomainHandle("Jane", "Doe"))
	},
	"contabo_domain_auth_code": func(fake *fakeapi.Server) string {
		fake.AddDomain("example.com", "CA1O1")
		return `
  domain   = "example.com"
  triggers = { run = "1" }`
	},
	"contabo_domain_dnssec": func(fake *fakeapi.Server) string {
		fake.AddDomain("example.com", "CA1O1")
		return `
  domain      = "example.com"
  dnssec_keys = ["example.com. IN DNSKEY 257 3 13 AAAABBBB"]`
	},
	"contabo_domain_handle": func(*fakeapi.Server) string {
		return `
  handle_type  = "organization"
  alias        = "main"
  first_name   = "Jane"
  last_name    = "Doe"
  organization = "Example GmbH"
  email        = "jane@example.com"
  gender       = "na"
  address      = { street = "Main Street", street_number = "12", zip_code = "80331", city = "Munich", region = "Bavaria", country = "DE", siret = "73282932000074" }
  phone        = { prefix = "+49", number = "891234567" }
  fax          = { prefix = "+49", number = "899999" }
  birth_info   = { date = "1990-05-17", city = "Munich", zip_code = "80331", country = "DE" }
  legal_status = "association"
  pin          = "MRORSS77T05E472I"
  nic_it_entity_type     = "company"
  sidn_legal_form        = "BV"
  sidn_legal_form_reg_no = "12345678"
  is_default             = true`
	},
	"contabo_domain_transfer_out": func(fake *fakeapi.Server) string {
		fake.AddDomain("example.com", "CA1O1")
		fake.AddPendingTransferOut("example.com")
		return `
  domain   = "example.com"
  action   = "revoke"
  triggers = { run = "1" }`
	},
	"contabo_firewall": func(*fakeapi.Server) string {
		return `
  name        = "web"
  description = "HTTP for everyone"
  status      = "inactive"
  rules = { inbound = [
    {
      protocol     = "tcp"
      dest_ports   = ["443", "80", "8000-8100"]
      src_cidr     = { ipv4 = ["AnyIPv4", "10.1.2.3/8"], ipv6 = ["AnyIPv6"] }
      action       = "accept"
      status       = "active"
      display_name = "HTTP"
    },
    { protocol = "icmp" },
  ] }
  timeouts { update = "5m" }`
	},
	"contabo_firewall_assignment": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  firewall_id = %q
  instance_id = 100
  timeouts {
    create = "5m"
    delete = "5m"
  }`, fake.AddFirewall("web"))
	},
	"contabo_image": func(*fakeapi.Server) string {
		return `
  name        = "Rocky Linux"
  description = "For the cluster nodes"
  url         = "https://example.com/rocky.qcow2"
  os_type     = "Linux"
  version     = "1.12.0"
  timeouts { create = "5m" }`
	},
	"contabo_instance": func(*fakeapi.Server) string {
		return `
  display_name   = "web"
  product_id     = "V154"
  region         = "US-east"
  image_id       = "image-1"
  application_id = "app-1"
  default_user   = "root"
  ssh_keys       = [12, 11]
  root_password  = 21
  user_data      = "#cloud-config"
  license        = "PleskHost"
  period         = 12
  power_state    = "stopped"
  stop_method    = "stop"
  additional_ips_add_on     = true
  backup_add_on             = true
  custom_image_add_on       = true
  private_networking_add_on = true
  extra_storage_add_on      = { ssd = ["1x1"], nvme = ["1x2"] }
  other_add_ons             = [{ id = 1019, quantity = 4 }]
  timeouts {
    create = "5m"
    update = "5m"
  }`
	},
	"contabo_instance_password_reset": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  instance_id   = %d
  root_password = 21
  ssh_keys      = [11]
  user_data     = "#cloud-config"
  triggers      = { run = "1" }`, fake.AddInstance("web"))
	},
	"contabo_instance_region_change": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  instance_id = %d
  region      = "US-east"
  method      = "installation"
  triggers    = { run = "1" }`, fake.AddInstance("web"))
	},
	"contabo_instance_rescue": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  instance_id   = %d
  root_password = 21
  ssh_keys      = [11]
  user_data     = "#cloud-config"
  triggers      = { run = "1" }`, fake.AddInstance("web"))
	},
	"contabo_instance_restart": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  instance_id = %d
  triggers    = { run = "1" }`, fake.AddInstance("web"))
	},
	"contabo_object_storage": func(*fakeapi.Server) string {
		return `
  region                   = "EU"
  display_name             = "backup"
  total_purchased_space_tb = 0.5
  auto_scaling             = { state = "enabled", size_limit_tb = 1 }
  timeouts {
    create = "5m"
    update = "5m"
  }`
	},
	"contabo_object_storage_credential_regeneration": func(fake *fakeapi.Server) string {
		storage := fake.AddObjectStorage("backup", "EU", 1)
		fake.AddObjectStorageCredential(fakeapi.OwnUserID, storage, 11)
		return fmt.Sprintf(`
  user_id           = %q
  object_storage_id = %q
  credential_id     = 11
  triggers          = { run = "1" }`, fakeapi.OwnUserID, storage)
	},
	"contabo_private_network": func(*fakeapi.Server) string {
		return `
  name        = "backend"
  description = "Web servers to database"
  region      = "US-east"`
	},
	"contabo_private_network_assignment": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  private_network_id = %d
  instance_id        = 100
  timeouts {
    create = "5m"
    delete = "5m"
  }`, fake.AddPrivateNetwork("backend", "EU"))
	},
	"contabo_ptr_record": func(*fakeapi.Server) string {
		return `
  ip  = "2001:db8::10"
  ptr = "mail.example.com"
  ttl = 600`
	},
	"contabo_ptr_record/ipv4": func(fake *fakeapi.Server) string {
		fake.AddPTR("192.0.2.10", "vmd1.contaboserver.net")
		return `
  ip  = "192.0.2.10"
  ptr = "mail.example.com"`
	},
	"contabo_remedy": func(*fakeapi.Server) string {
		return `
  object_type          = "vserver"
  object_id            = "4711"
  remedy_template_id   = 101
  remedy_collection_id = 34
  triggers             = { run = "1" }
  timeouts { create = "5m" }`
	},
	"contabo_role": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  name                 = "operators"
  admin                = false
  access_all_resources = false
  permissions = [
    { api_name = "/v1/tags", actions = ["READ"], resources = [%[1]d] },
    { api_name = "/v1/compute/instances", actions = ["READ", "CREATE"], resources = [%[1]d] },
  ]`, fake.AddTag("web", "#0A78C3"))
	},
	"contabo_secret": func(*fakeapi.Server) string {
		return `
  name  = "laptop"
  type  = "password"
  value = "Str0ng!Passw0rd"`
	},
	"contabo_secret/write_only": func(*fakeapi.Server) string {
		return `
  name             = "root"
  type             = "password"
  value_wo         = "Str0ng!Passw0rd"
  value_wo_version = 1`
	},
	"contabo_snapshot": func(*fakeapi.Server) string {
		return `
  instance_id = 12345
  name        = "before-upgrade"
  description = "Old database"`
	},
	"contabo_snapshot_rollback": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  instance_id = 12345
  snapshot_id = %q
  triggers    = { run = "1" }`, fake.AddSnapshot(12345, "before-upgrade"))
	},
	"contabo_tag": func(*fakeapi.Server) string {
		return `
  name        = "web"
  color       = "#0A78C3"
  description = "Everything customers see"`
	},
	"contabo_tag_assignment": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  tag_id        = %d
  resource_type = "instance"
  resource_id   = "23456"`, fake.AddTag("web", "#0A78C3"))
	},
	"contabo_user": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  first_name         = "Jane"
  last_name          = "Doe"
  email              = "Jane@example.com"
  locale             = "en"
  enabled            = true
  totp               = true
  secondary_email    = false
  send_invoice_email = true
  roles              = [%d]`, fake.AddRole("operators"))
	},
	"contabo_user_client_secret": func(*fakeapi.Server) string {
		return `
  triggers = { run = "1" }`
	},
	"contabo_user_email_change_request": func(*fakeapi.Server) string { return ownUserCommand("") },
	"contabo_user_email_verification": func(*fakeapi.Server) string {
		return ownUserCommand(`redirect_url = "https://example.com/welcome"`)
	},
	"contabo_user_password_reset": func(*fakeapi.Server) string {
		return ownUserCommand(`redirect_url = "https://example.com/welcome"`)
	},
	"contabo_user_recovery_codes_reset": func(fake *fakeapi.Server) string {
		fake.ChangeUser(fakeapi.OwnUserID, func(u *contabo.UserResponse) { u.Totp = true })
		return ownUserCommand("")
	},
	"contabo_vip_assignment": func(fake *fakeapi.Server) string {
		fake.AddVIP("203.0.113.10")
		return `
  ip            = "203.0.113.10"
  resource_type = "bare-metal"
  resource_id   = 100
  timeouts {
    create = "5m"
    delete = "5m"
  }`
	},
}

func ownUserCommand(more string) string {
	return fmt.Sprintf(`
  user_id  = %q
  triggers = { run = "1" }
  %s`, fakeapi.OwnUserID, more)
}

// asResource writes a resource of the type named by a key of resourceConfigs.
func asResource(key, arguments string) string {
	typeName, _, _ := strings.Cut(key, "/")
	return fmt.Sprintf("resource %q \"it\" {%s\n}\n", typeName, arguments)
}

// resourceTypes lists the types of the resources the provider offers.
func resourceTypes(ctx context.Context) []string {
	var types []string
	for _, create := range New("test")().Resources(ctx) {
		var described resource.MetadataResponse
		create().Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "contabo"}, &described)
		types = append(types, described.TypeName)
	}
	return types
}

func TestEveryResourceHasAConfiguration(t *testing.T) {
	types := resourceTypes(t.Context())
	if len(types) == 0 {
		t.Fatal("the provider names no resources")
	}
	for _, name := range types {
		if resourceConfigs[name] == nil {
			t.Errorf("%s has no entry in resourceConfigs, so nothing tests that a release keeps its state and configuration working", name)
		}
	}
}
