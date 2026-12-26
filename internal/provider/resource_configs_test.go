package provider

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

// resourceConfigs has the arguments of one resource of every type, with every
// argument set that can be. What excludes each other, such as a secret that is
// stored and one that is not, is in variants named "<type>/<variant>". The variant
// "defaults" leaves out what has a default, because a changed default shows only
// where the argument is not set. The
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
	"contabo_check/defaults": func(*fakeapi.Server) string {
		return `
  object_id         = "4711"
  check_template_id = 12`
	},
	"contabo_check_collection": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  object_type                  = "vserver"
  object_id                    = "4711"
  check_collection_template_id = %d
  triggers                     = { run = "1" }
  timeouts { create = "5m" }`, fake.AddCheckCollectionTemplate("all"))
	},
	"contabo_check_collection/defaults": func(fake *fakeapi.Server) string {
		return fmt.Sprintf(`
  object_id                    = "4711"
  check_collection_template_id = %d`, fake.AddCheckCollectionTemplate("all"))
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
	"contabo_dns_record/defaults": func(fake *fakeapi.Server) string {
		fake.AddDNSZone("example.com")
		return `
  zone_name = "example.com"
  type      = "MX"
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
	"contabo_dns_zone/force_destroy": func(*fakeapi.Server) string {
		return `
  zone_name     = "example.com"
  force_destroy = true`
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
	// Every argument of this one fits a person as well.
	"contabo_domain_handle/plain": func(*fakeapi.Server) string {
		return `
  handle_type  = "organization"
  first_name   = "Jane"
  last_name    = "Doe"
  organization = "Example GmbH"
  email        = "jane@example.com"
  gender       = "na"
  address      = { street = "Main Street", street_number = "12", zip_code = "80331", city = "Munich", country = "DE" }
  phone        = { prefix = "+49", number = "891234567" }`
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
	"contabo_firewall/defaults": func(*fakeapi.Server) string {
		return `
  name  = "web"
  rules = { inbound = [
    { protocol = "tcp", dest_ports = ["22"], src_cidr = { ipv4 = ["203.0.113.7/32"] } },
    { protocol = "tcp", src_cidr = { ipv6 = ["2001:db8::/32"] } },
  ] }`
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
	"contabo_image/defaults": func(*fakeapi.Server) string {
		return `
  name    = "Rocky Linux"
  url     = "https://example.com/rocky.qcow2"
  os_type = "Linux"
  version = "1.12.0"`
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
	"contabo_instance/defaults": func(*fakeapi.Server) string {
		return `
  display_name = "web"`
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
	"contabo_private_network/defaults": func(*fakeapi.Server) string {
		return `
  name = "backend"`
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
	"contabo_remedy/defaults": func(*fakeapi.Server) string {
		return `
  object_id          = "4711"
  remedy_template_id = 101`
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
	"contabo_role/defaults": func(*fakeapi.Server) string {
		return `
  name = "operators"`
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
	"contabo_tag/defaults": func(*fakeapi.Server) string {
		return `
  name  = "web"
  color = "#0A78C3"`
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
	"contabo_user/defaults": func(*fakeapi.Server) string {
		return `
  first_name = "Jane"
  last_name  = "Doe"
  email      = "jane@example.com"
  locale     = "en"`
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
	"contabo_vip_assignment/defaults": func(fake *fakeapi.Server) string {
		fake.AddVIP("203.0.113.10")
		return `
  ip          = "203.0.113.10"
  resource_id = 100`
	},
}

// lastReleaseWithout names, for each entry of resourceConfigs with an argument that
// is newer than a release, the last release that does not know it. That release
// cannot create the entry, so the test of the upgrade from it leaves it out.
var lastReleaseWithout = map[string]string{
	"contabo_dns_zone/force_destroy": "0.2.0",
}

// A planChange is one argument changed in a configuration of resourceConfigs, and
// what has to be planned for it.
type planChange struct {
	argument, from, to string
	action             plancheck.ResourceActionType
}

const (
	replaced = plancheck.ResourceActionReplace
	inPlace  = plancheck.ResourceActionUpdate
)

// planChanges has every argument whose change makes a new object, because a rule
// that is lost shows only when the argument changes: the change would then be sent
// to an object that cannot take it, or not at all. The arguments that install a
// server again are here too: they must not order another server.
var planChanges = map[string][]planChange{
	"contabo_check": {
		{"object_id", `"4711"`, `"4712"`, replaced},
		{"check_template_id", "= 12", "= 13", replaced},
		{"check_collection_id", "= 34", "= 35", replaced},
		{"triggers", `"1"`, `"2"`, replaced},
	},
	"contabo_check_collection": {
		{"object_id", `"4711"`, `"4712"`, replaced},
		{"check_collection_template_id", "check_collection_template_id = ", "check_collection_template_id = 9", replaced},
		{"triggers", `"1"`, `"2"`, replaced},
	},
	"contabo_dns_record": {
		{"zone_name", `"example.com"`, `"example.net"`, replaced},
		{"name", `"_imaps._tcp"`, `"_imap._tcp"`, replaced},
	},
	"contabo_dns_records": {{"zone_name", `"example.com"`, `"example.net"`, replaced}},
	"contabo_dns_zone": {
		{"zone_name", `"example.com"`, `"example.net"`, replaced},
		{"force_destroy", `"example.com"`, "\"example.com\"\n  force_destroy = true", inPlace},
	},
	"contabo_domain": {{"domain", `= "example.com"`, `= "example.net"`, replaced}},
	"contabo_domain_auth_code": {
		{"domain", `"example.com"`, `"example.net"`, replaced},
		{"triggers", `"1"`, `"2"`, replaced},
	},
	"contabo_domain_dnssec": {{"domain", `= "example.com"`, `= "example.net"`, replaced}},
	"contabo_domain_handle": {
		{"first_name", `"Jane"`, `"Joan"`, replaced},
		{"last_name", `"Doe"`, `"Roe"`, replaced},
		{"organization", `"Example GmbH"`, `"Example AG"`, replaced},
	},
	"contabo_domain_handle/plain": {{"handle_type", `"organization"`, `"person"`, replaced}},
	"contabo_domain_transfer_out": {
		{"domain", `"example.com"`, `"example.net"`, replaced},
		{"action", `"revoke"`, `"confirm"`, replaced},
		{"triggers", `"1"`, `"2"`, replaced},
	},
	"contabo_firewall_assignment": {
		{"firewall_id", `firewall_id = "`, `firewall_id = "f`, replaced},
		{"instance_id", "= 100", "= 101", replaced},
	},
	"contabo_image": {
		{"url", "rocky.qcow2", "other.qcow2", replaced},
		{"os_type", `"Linux"`, `"Windows"`, replaced},
		{"version", `"1.12.0"`, `"1.13.0"`, replaced},
	},
	"contabo_instance": {
		{"product_id", `"V154"`, `"V153"`, replaced},
		{"license", `"PleskHost"`, `"PleskPro"`, replaced},
		{"period", "= 12", "= 24", replaced},
		{"additional_ips_add_on", "additional_ips_add_on     = true", "additional_ips_add_on = false", replaced},
		{"custom_image_add_on", "custom_image_add_on       = true", "custom_image_add_on = false", replaced},
		{"extra_storage_add_on", `"1x1"`, `"2x1"`, replaced},
		{"other_add_ons", "quantity = 4", "quantity = 5", replaced},
		{"image_id", `"image-1"`, `"image-2"`, inPlace},
		{"application_id", `"app-1"`, `"app-2"`, inPlace},
		{"default_user", `"root"`, `"admin"`, inPlace},
		{"ssh_keys", "[12, 11]", "[12]", inPlace},
		{"root_password", "= 21", "= 22", inPlace},
		{"user_data", `"#cloud-config"`, `"#cloud-config\n"`, inPlace},
	},
	"contabo_instance_password_reset": {
		{"instance_id", "instance_id   = ", "instance_id   = 9", replaced},
		{"root_password", "= 21", "= 22", replaced},
		{"ssh_keys", "[11]", "[12]", replaced},
		{"user_data", `"#cloud-config"`, `"#cloud-config\n"`, replaced},
		{"triggers", `"1"`, `"2"`, replaced},
	},
	"contabo_instance_region_change": {
		{"instance_id", "instance_id = ", "instance_id = 9", replaced},
		{"region", `"US-east"`, `"US-west"`, replaced},
		{"method", `"installation"`, `"migration"`, replaced},
		{"triggers", `"1"`, `"2"`, replaced},
	},
	"contabo_instance_rescue": {
		{"instance_id", "instance_id   = ", "instance_id   = 9", replaced},
		{"root_password", "= 21", "= 22", replaced},
		{"ssh_keys", "[11]", "[12]", replaced},
		{"user_data", `"#cloud-config"`, `"#cloud-config\n"`, replaced},
		{"triggers", `"1"`, `"2"`, replaced},
	},
	"contabo_instance_restart": {
		{"instance_id", "instance_id = ", "instance_id = 9", replaced},
		{"triggers", `"1"`, `"2"`, replaced},
	},
	"contabo_object_storage": {{"region", `"EU"`, `"US-central"`, replaced}},
	"contabo_object_storage_credential_regeneration": {
		{"user_id", `user_id           = "`, `user_id           = "f`, replaced},
		{"object_storage_id", `object_storage_id = "`, `object_storage_id = "f`, replaced},
		{"credential_id", "= 11", "= 12", replaced},
		{"triggers", `"1"`, `"2"`, replaced},
	},
	"contabo_private_network": {{"region", `"US-east"`, `"EU"`, replaced}},
	"contabo_private_network_assignment": {
		{"private_network_id", "private_network_id = ", "private_network_id = 9", replaced},
		{"instance_id", "instance_id        = 100", "instance_id = 101", replaced},
	},
	"contabo_ptr_record": {
		{"ip", `"2001:db8::10"`, `"2001:db8::11"`, replaced},
		{"ttl", "= 600", "= 601", replaced},
	},
	"contabo_remedy": {
		{"object_id", `"4711"`, `"4712"`, replaced},
		{"remedy_template_id", "= 101", "= 102", replaced},
		{"remedy_collection_id", "= 34", "= 35", replaced},
		{"triggers", `"1"`, `"2"`, replaced},
	},
	"contabo_secret":            {{"type", `"password"`, `"ssh"`, replaced}},
	"contabo_secret/write_only": {{"type", `"password"`, `"ssh"`, replaced}},
	"contabo_snapshot":          {{"instance_id", "= 12345", "= 12346", replaced}},
	"contabo_snapshot_rollback": {
		{"instance_id", "= 12345", "= 12346", replaced},
		{"snapshot_id", `snapshot_id = "`, `snapshot_id = "f`, replaced},
		{"triggers", `"1"`, `"2"`, replaced},
	},
	"contabo_tag_assignment": {
		{"tag_id", "tag_id        = ", "tag_id        = 9", replaced},
		{"resource_type", `"instance"`, `"image"`, replaced},
		{"resource_id", `"23456"`, `"23457"`, replaced},
	},
	"contabo_user": {
		{"email", `"Jane@example.com"`, `"doe@example.com"`, replaced},
	},
	"contabo_user_client_secret": {{"triggers", `"1"`, `"2"`, replaced}},
	"contabo_user_email_change_request": {
		{"user_id", `user_id  = "`, `user_id  = "f`, replaced},
		{"triggers", `"1"`, `"2"`, replaced},
	},
	"contabo_user_email_verification": {
		{"user_id", `user_id  = "`, `user_id  = "f`, replaced},
		{"triggers", `"1"`, `"2"`, replaced},
		{"redirect_url", "/welcome", "/hello", replaced},
	},
	"contabo_user_password_reset": {
		{"user_id", `user_id  = "`, `user_id  = "f`, replaced},
		{"triggers", `"1"`, `"2"`, replaced},
		{"redirect_url", "/welcome", "/hello", replaced},
	},
	"contabo_user_recovery_codes_reset": {
		{"user_id", `user_id  = "`, `user_id  = "f`, replaced},
		{"triggers", `"1"`, `"2"`, replaced},
	},
	"contabo_vip_assignment": {
		{"ip", `"203.0.113.10"`, `"203.0.113.11"`, replaced},
		{"resource_type", `"bare-metal"`, `"instances"`, replaced},
		{"resource_id", "= 100", "= 101", replaced},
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

// The rules for a new object and the defaults are read from the schema, so that an
// argument that gains or loses one is noticed here, without a released version.
func TestEveryDefaultAndEveryReplacementIsInAConfiguration(t *testing.T) {
	ctx := t.Context()
	for _, create := range New("test")().Resources(ctx) {
		var described resource.MetadataResponse
		var defined resource.SchemaResponse
		r := create()
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "contabo"}, &described)
		r.Schema(ctx, resource.SchemaRequest{}, &defined)

		changed := map[string]bool{}
		for key, changes := range planChanges {
			if name, _, _ := strings.Cut(key, "/"); name == described.TypeName {
				for _, c := range changes {
					changed[c.argument] = changed[c.argument] || c.action == replaced
				}
			}
		}
		for name, attribute := range defined.Schema.Attributes {
			replaces := false
			fields := reflect.ValueOf(attribute)
			modifiers := fields.FieldByName("PlanModifiers")
			for i := range modifiers.Len() {
				replaces = replaces || strings.Contains(modifiers.Index(i).Interface().(planmodifier.Describer).Description(ctx), "destroy and recreate")
			}
			// These have a rule of their own that the schema does not show.
			ownRule := described.TypeName == "contabo_instance" ||
				slices.Contains([]string{"contabo_dns_record.name", "contabo_user.email"}, described.TypeName+"."+name)
			// "vserver" is the only value there is, so it cannot change.
			if name != "object_type" && !ownRule && replaces != changed[name] {
				t.Errorf("%s.%s: a change makes a new object by the schema: %v, by planChanges: %v", described.TypeName, name, replaces, changed[name])
			}

			if fields.FieldByName("Default").IsValid() && !fields.FieldByName("Default").IsNil() && !leftOut(t, described.TypeName, name) {
				t.Errorf("%s.%s has a default, but no entry of resourceConfigs leaves it out", described.TypeName, name)
			}
		}
	}
}

func leftOut(t *testing.T, typeName, argument string) bool {
	t.Helper()
	set := regexp.MustCompile(`(?m)^\s*` + argument + `\s*=`)
	for key, arguments := range resourceConfigs {
		if name, _, _ := strings.Cut(key, "/"); name == typeName && !set.MatchString(arguments(fakeapi.New(t))) {
			return true
		}
	}
	return false
}
