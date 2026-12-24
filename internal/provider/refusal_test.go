package provider

import (
	"flag"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/api"
	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

// call is an operation of Contabo's API and what the user reads when it is
// refused: "Could not <doing>".
type call struct{ operation, doing string }

// refusedUpdate is a change that is made in place by one call.
type refusedUpdate struct {
	call
	from, to string // text of the arguments that is replaced
	// readBack is what the user reads when the change went through and only
	// looking at it afterwards is refused. Empty when nothing is read back.
	readBack string
}

type refusalCase struct {
	// arguments replaces the entry in resourceConfigs, for a resource with
	// arguments that cannot be changed back and forth.
	arguments func(fake *fakeapi.Server) string

	create call
	// readBack is what the user reads when the object was created and only
	// looking at it afterwards is refused. Empty when nothing is read back.
	readBack string
	read     call // empty for a command, which leaves nothing to read
	updates  []refusedUpdate
	remove   call // empty when destroying the resource calls nothing
}

var refusalCases = map[string]refusalCase{
	"contabo_account_default": {
		create:   call{"makeDefaultAccount", "make the account the default"},
		readBack: "read the default account after changing it",
		read:     call{"listUserAccounts", "read the default account"},
		updates: []refusedUpdate{{call{"makeDefaultAccount", "make the account the default"},
			"tenant_id   = \"INT\"\n  customer_id = \"222\"", "tenant_id   = \"DE\"\n  customer_id = \"54321\"",
			"read the default account after changing it"}},
	},
	"contabo_check": {
		create:   call{"startExtCheck", "start the check"},
		readBack: "get the result of the check",
		read:     call{"getExtCheck", "read the check"},
	},
	"contabo_check_collection": {
		create:   call{"startExtCheckCollection", "start the check collection"},
		readBack: "get the results of the check collection",
		read:     call{"getExtCheckCollection", "read the check collection"},
	},
	"contabo_dns_record": {
		create:   call{"createDnsZoneRecord", "create the DNS record"},
		readBack: "read the DNS record after creating it",
		read:     call{"retrieveDnsZoneRecordsList", "read the DNS record"},
		updates: []refusedUpdate{{call{"updateDnsZoneRecord", "change the DNS record"},
			`"mail.example.com"`, `"mx.example.com"`, "read the DNS record after changing it"}},
		remove: call{"deleteDnsZoneRecord", "delete the DNS record"},
	},
	"contabo_dns_records": {
		create:   call{"createDnsZoneRecord", "create the DNS records"},
		readBack: "read the DNS records after creating them",
		read:     call{"retrieveDnsZoneRecordsList", "read the DNS records"},
		updates: []refusedUpdate{
			{call{"updateDnsZoneRecord", "change the DNS records"}, `"192.0.2.10"`, `"192.0.2.11"`, "read the DNS records after changing them"},
			{call{"createDnsZoneRecord", "change the DNS records"}, "records = {", "records = {\n    more = { name = \"more\", type = \"A\", data = \"192.0.2.12\" }",
				"read the DNS records after changing them"},
			{call{"bulkDeleteDnsZoneRecords", "change the DNS records"}, `    spf   = { type = "TXT", data = "v=spf1 mx -all" }`, "",
				"read the DNS records after changing them"},
		},
		remove: call{"bulkDeleteDnsZoneRecords", "delete the DNS records"},
	},
	"contabo_dns_zone": {
		create:   call{"createDnsZone", "create the DNS zone"},
		readBack: "read the DNS zone after creating it",
		read:     call{"retrieveDnsZone", "read the DNS zone"},
		remove:   call{"deleteDnsZone", "delete the DNS zone"},
	},
	"contabo_domain": {
		arguments: func(fake *fakeapi.Server) string {
			return fmt.Sprintf(`
  domain      = "example.com"
  handles     = { owner = %[1]q, admin = %[1]q, tech = %[1]q, zone = %[1]q }
  nameservers = [{ hostname = "ns1.contabo.net" }, { hostname = "ns2.contabo.net" }]
  cancelled   = false`, fake.AddDomainHandle("Jane", "Doe"))
		},
		create: call{"orderDomain", "order the domain"},
		read:   call{"retrieveDomain", "read the domain"},
		updates: []refusedUpdate{
			{call{"updateDomain", "change the domain"}, "ns2.contabo.net", "ns3.contabo.net", "change the domain"},
			{call{"cancelDomain", "cancel the domain"}, "= false", "= true", "read the domain after changing it"},
		},
		remove: call{"cancelDomain", "cancel the domain"},
	},
	"contabo_domain_auth_code": {create: call{"getAuthCode", "get the auth code of the domain"}},
	"contabo_domain_dnssec": {
		create: call{"setDnsSecKeys", "set the DNSSEC keys of the domain"},
		read:   call{"retrieveDomain", "read the DNSSEC keys of the domain"},
		updates: []refusedUpdate{{call{"setDnsSecKeys", "set the DNSSEC keys of the domain"},
			"AAAABBBB", "CCCCDDDD", ""}},
		remove: call{"removeDnsSecKeys", "remove the DNSSEC keys of the domain"},
	},
	"contabo_domain_handle": {
		create:   call{"createHandle", "create the domain handle"},
		readBack: "read the domain handle after creating it",
		read:     call{"retrieveHandle", "read the domain handle"},
		updates: []refusedUpdate{{call{"updateHandle", "change the domain handle"},
			"jane@example.com", "doe@example.com", "read the domain handle after changing it"}},
		remove: call{"removeHandle", "delete the domain handle"},
	},
	"contabo_domain_transfer_out": {create: call{"revokeDomainTransferOut", "refuse the transfer of the domain"}},
	"contabo_firewall": {
		create:   call{"createFirewall", "create the firewall"},
		readBack: "read the firewall after creating it",
		read:     call{"retrieveFirewall", "read the firewall"},
		updates: []refusedUpdate{
			{call{"putFirewall", "change the rules of the firewall"}, `"443"`, `"8443"`, "read the firewall after changing it"},
			{call{"patchFirewall", "change the firewall"}, `"HTTP for everyone"`, `"HTTP"`, "read the firewall after changing it"},
		},
		remove: call{"deleteFirewall", "delete the firewall"},
	},
	"contabo_firewall_assignment": {
		create:   call{"assignInstanceFirewall", "put the server on the firewall"},
		readBack: "put the server on the firewall",
		read:     call{"retrieveFirewall", "read the servers of the firewall"},
		remove:   call{"unassignInstanceFirewall", "take the server off the firewall"},
	},
	"contabo_image": {
		create:   call{"createCustomImage", "create the image"},
		readBack: "create the image",
		read:     call{"retrieveImage", "read the image"},
		updates: []refusedUpdate{{call{"updateImage", "change the image"},
			`"Rocky Linux"`, `"Rocky"`, "read the image after changing it"}},
		remove: call{"deleteImage", "delete the image"},
	},
	"contabo_instance": {
		arguments: func(*fakeapi.Server) string {
			return `
  display_name  = "web"
  image_id      = "image-1"
  root_password = 21
  power_state   = "running"`
		},
		create:   call{"createInstance", "order the server"},
		readBack: "finish setting up the server",
		read:     call{"retrieveInstance", "read the server"},
		updates: []refusedUpdate{
			{call{"patchInstance", "rename the server"}, `"web"`, `"web-1"`, "read the server after changing it"},
			{call{"reinstallInstance", "install the server again"}, `"image-1"`, `"image-2"`, "install the server again"},
			// No readBack: a server that was just told to stop is still reported
			// as running for a while, so what the next plan sees is a matter of time.
			{call{"shutdown", "change the power state of the server"}, `"running"`, `"stopped"`, ""},
		},
		remove: call{"cancelInstance", "cancel the server"},
	},
	"contabo_instance_password_reset": {create: call{"resetPasswordAction", "reset the password of the server"}},
	"contabo_instance_region_change":  {create: call{"requestRegionChange", "request the move to another region"}},
	"contabo_instance_rescue":         {create: call{"rescue", "boot the rescue system"}},
	"contabo_instance_restart":        {create: call{"restart", "restart the server"}},
	"contabo_object_storage": {
		// The order that cannot be looked at has a test of its own, because
		// Contabo sells one storage per region and refuses to replace it.
		create: call{"createObjectStorage", "order the object storage"},
		read:   call{"retrieveObjectStorage", "read the object storage"},
		updates: []refusedUpdate{
			{call{"updateObjectStorage", "rename the object storage"}, `"backup"`, `"archive"`, "see the change to the object storage through"},
			{call{"upgradeObjectStorage", "change the size or automatic growth of the object storage"}, "size_limit_tb = 1", "size_limit_tb = 2",
				"see the change to the object storage through"},
		},
		remove: call{"CancelObjectStorage", "cancel the object storage"},
	},
	"contabo_object_storage_credential_regeneration": {
		create: call{"regenerateObjectStorageCredentials", "replace the secret key"},
		read:   call{"getObjectStorageCredentials", "read the keys of the object storage"},
	},
	"contabo_private_network": {
		create:   call{"createPrivateNetwork", "create the private network"},
		readBack: "read the private network after creating it",
		read:     call{"retrievePrivateNetwork", "read the private network"},
		updates: []refusedUpdate{{call{"patchPrivateNetwork", "change the private network"},
			`"backend"`, `"database"`, "read the private network after changing it"}},
		remove: call{"deletePrivateNetwork", "delete the private network"},
	},
	"contabo_private_network_assignment": {
		create:   call{"assignInstancePrivateNetwork", "add the server to the private network"},
		readBack: "add the server to the private network",
		read:     call{"retrievePrivateNetwork", "read the servers of the private network"},
		remove:   call{"unassignInstancePrivateNetwork", "take the server out of the private network"},
	},
	"contabo_ptr_record": {
		create:   call{"createPtrRecord", "set the reverse DNS name"},
		readBack: "read the reverse DNS name after setting it",
		read:     call{"retrievePtrRecord", "read the reverse DNS name"},
		updates: []refusedUpdate{{call{"updatePtrRecord", "change the reverse DNS name"},
			`"mail.example.com"`, `"mx.example.com"`, "read the reverse DNS name after changing it"}},
		remove: call{"deletePtrRecord", "delete the reverse DNS name"},
	},
	"contabo_ptr_record/ipv4": {
		create:   call{"updatePtrRecord", "set the reverse DNS name"},
		readBack: "read the reverse DNS name after setting it",
		read:     call{"retrievePtrRecord", "read the reverse DNS name"},
	},
	"contabo_remedy": {
		create:   call{"startExtRemedy", "start the remedy"},
		readBack: "repair the server",
		read:     call{"getExtRemedy", "read the remedy"},
	},
	"contabo_role": {
		create:   call{"createRole", "create the role"},
		readBack: "read the role after creating it",
		read:     call{"retrieveRole", "read the role"},
		updates: []refusedUpdate{{call{"updateRole", "change the role"},
			`"operators"`, `"admins"`, "read the role after changing it"}},
		remove: call{"deleteRole", "delete the role"},
	},
	"contabo_secret": {
		create: call{"createSecret", "create the secret"},
		read:   call{"retrieveSecret", "read the secret"},
		updates: []refusedUpdate{
			{call{"updateSecret", "change the secret"}, `"laptop"`, `"desktop"`, "read the secret after changing it"},
			{call{"updateSecret", "change the secret"}, "Str0ng!Passw0rd", "0ther!Passw0rd", "read the secret after changing it"},
		},
		remove: call{"deleteSecret", "delete the secret"},
	},
	"contabo_secret/write_only": {
		create: call{"createSecret", "create the secret"},
		read:   call{"retrieveSecret", "read the secret"},
		updates: []refusedUpdate{{call{"updateSecret", "change the secret"},
			"\"Str0ng!Passw0rd\"\n  value_wo_version = 1", "\"0ther!Passw0rd\"\n  value_wo_version = 2", "read the secret after changing it"}},
		remove: call{"deleteSecret", "delete the secret"},
	},
	"contabo_snapshot": {
		create:   call{"createSnapshot", "take the snapshot"},
		readBack: "read the snapshot after taking it",
		read:     call{"retrieveSnapshot", "read the snapshot"},
		updates: []refusedUpdate{{call{"updateSnapshot", "change the snapshot"},
			`"Old database"`, `"Older database"`, "read the snapshot after changing it"}},
		remove: call{"deleteSnapshot", "delete the snapshot"},
	},
	"contabo_snapshot_rollback": {create: call{"rollbackSnapshot", "roll the server back to the snapshot"}},
	"contabo_tag": {
		create:   call{"createTag", "create the tag"},
		readBack: "read the tag after creating it",
		read:     call{"retrieveTag", "read the tag"},
		updates:  []refusedUpdate{{call{"updateTag", "change the tag"}, `"web"`, `"www"`, "read the tag after changing it"}},
		remove:   call{"deleteTag", "delete the tag"},
	},
	"contabo_tag_assignment": {
		create:   call{"createAssignment", "put the tag on the object"},
		readBack: "read the tag assignment after creating it",
		read:     call{"retrieveAssignment", "read the tag assignment"},
		remove:   call{"deleteAssignment", "take the tag off the object"},
	},
	"contabo_user": {
		create:   call{"createUser", "create the user"},
		readBack: "read the user after creating it",
		read:     call{"retrieveUser", "read the user"},
		updates:  []refusedUpdate{{call{"updateUser", "change the user"}, `"Doe"`, `"Roe"`, "read the user after changing it"}},
		remove:   call{"deleteUser", "delete the user"},
	},
	"contabo_user_client_secret":        {create: call{"generateClientSecret", "replace the client secret"}},
	"contabo_user_email_change_request": {create: call{"requestEmailChange", "request the change of the e-mail address"}},
	"contabo_user_email_verification":   {create: call{"resendEmailVerification", "send the e-mail that confirms the address"}},
	"contabo_user_password_reset":       {create: call{"resetPassword", "send the e-mail for a new password"}},
	"contabo_user_recovery_codes_reset": {create: call{"requestRecoveryCodesReset", "request new recovery codes"}},
	"contabo_vip_assignment": {
		create:   call{"assignIp", "put the VIP address on the server"},
		readBack: "put the VIP address on the server",
		read:     call{"retrieveVip", "read the VIP address"},
		remove:   call{"unassignIp", "take the VIP address off the server"},
	},
}

// refusal matches the error of a refused call: what could not be done, and
// Contabo's own reason. The words may be wrapped anywhere.
func refusal(doing string) *regexp.Regexp {
	words := func(text string) string {
		return strings.Join(strings.Fields(regexp.QuoteMeta(text)), `\s+`)
	}
	return regexp.MustCompile(`(?s)` + words("Error: Could not "+doing) + `.*` + words("Contabo refused") + `.*` + words("403 Forbidden: "+fakeapi.RefusalMessage))
}

// TestRefusedCalls lets Contabo refuse every call a resource makes, one after
// the other. Each time the error has to name what failed, and the state has to
// go on telling the truth: an object that exists is not forgotten, and one that
// does not is not recorded.
func TestRefusedCalls(t *testing.T) {
	refused := map[string]bool{}
	start := func(t *testing.T) *fakeapi.Server {
		t.Helper()
		fake := fakeapi.New(t)
		t.Cleanup(func() {
			for _, operation := range fake.Refused() {
				refused[operation] = true
			}
		})
		return fake
	}
	t.Run("costs", func(t *testing.T) { whatCostsMoneyOrDataIsNotRepeated(t, start) })
	t.Run("one attribute", func(t *testing.T) { refusedCallsOfOneAttribute(t, start) })
	for _, name := range resourceTypes(t.Context()) {
		if _, ok := refusalCases[name]; !ok {
			t.Errorf("%s has no entry in refusalCases, so nothing tests what happens when Contabo refuses one of its calls", name)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(refusalCases)) {
		t.Run(key, func(t *testing.T) {
			c := refusalCases[key]
			fake := start(t)
			arguments := c.arguments
			if arguments == nil {
				arguments = resourceConfigs[key]
			}
			config := against(fake) + asResource(key, arguments(fake))
			address := strings.Split(key, "/")[0] + ".it"

			var steps []resource.TestStep
			step := func(refuse func(), s resource.TestStep) {
				name := fmt.Sprintf("step %d", len(steps)+1)
				failed := s.ExpectError != nil
				s.PreConfig = func() {
					fake.Accept()
					if refuse != nil {
						refuse()
					}
				}
				if !failed {
					check := s.Check
					s.Check = func(state *terraform.State) error {
						if n := fake.Accept(); n != 0 {
							return fmt.Errorf("%s succeeded although Contabo refused %d calls", name, n)
						}
						if check != nil {
							return check(state)
						}
						return nil
					}
				}
				steps = append(steps, s)
			}
			fails := func(config string, refuse func(), doing string) {
				step(refuse, resource.TestStep{Config: config, ExpectError: refusal(doing)})
			}
			works := func(config string, actions ...plancheck.ResourceActionType) {
				s := resource.TestStep{Config: config}
				if len(actions) > 0 {
					s.ConfigPlanChecks = planned(address, actions[0])
				}
				step(nil, s)
			}

			// Nothing was created, so nothing may be in the state: the next plan
			// creates and does not replace.
			fails(config, func() { fake.Refuse(c.create.operation) }, c.create.doing)
			if c.readBack != "" {
				step(func() { fake.RefuseAfter(c.create.operation, c.read.operation) }, resource.TestStep{
					Config: config, ConfigPlanChecks: planned(address, plancheck.ResourceActionCreate), ExpectError: refusal(c.readBack),
				})
				// It was created, so it has to be known, or it would be left
				// behind at Contabo.
				works(config, plancheck.ResourceActionReplace)
			} else {
				works(config, plancheck.ResourceActionCreate)
			}

			if c.read.operation != "" {
				fails(config, func() { fake.Refuse(c.read.operation) }, c.read.doing)
				works(config, plancheck.ResourceActionNoop)
			}
			for _, u := range c.updates {
				changed := strings.Replace(config, u.from, u.to, 1)
				if changed == config {
					t.Fatalf("%q is not in the configuration", u.from)
				}
				fails(changed, func() { fake.Refuse(u.operation) }, u.doing)
				works(config, plancheck.ResourceActionNoop)
				if u.readBack != "" {
					fails(changed, func() { fake.RefuseAfter(u.operation, c.read.operation) }, u.readBack)
					// Contabo has the new value, so going back is a change.
					works(config, plancheck.ResourceActionUpdate)
				}
			}
			if c.remove.operation != "" {
				fails(against(fake), func() { fake.Refuse(c.remove.operation) }, c.remove.doing)
				works(config, plancheck.ResourceActionNoop)
			}
			step(nil, resource.TestStep{Config: against(fake)})

			resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: steps})
		})
	}

	if strings.Contains(flag.Lookup("test.run").Value.String(), "/") || flag.Lookup("test.skip").Value.String() != "" {
		return // only some of the cases ran
	}
	changes := changesOfResources(t)
	for _, operation := range changes {
		if !refused[operation] {
			t.Errorf("a resource calls %s, but no test here lets Contabo refuse it", operation)
		}
	}
	t.Logf("looked for a refusal of each of the %d operations with which a resource changes something", len(changes))
}

// changesOfResources lists the operations other than reads that the code of a
// resource calls. What only a data source or an ephemeral resource calls is left out:
// neither has a state that a refusal could make untrue.
func changesOfResources(t *testing.T) []string {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromData(api.Description)
	if err != nil {
		t.Fatal(err)
	}
	callers := callersOfClientMethods(t)
	var changes []string
	for _, item := range doc.Paths.Map() {
		for method, operation := range item.Operations() {
			id := operation.OperationID
			files := callers[strings.ToUpper(id[:1])+id[1:]]
			if method != http.MethodGet && slices.ContainsFunc(files, func(file string) bool {
				return !strings.HasSuffix(file, "_data_source`") && !strings.HasSuffix(file, "_ephemeral`")
			}) {
				changes = append(changes, id)
			}
		}
	}
	slices.Sort(changes)
	return changes
}

// An order that went through but cannot be looked at must be in the state, or
// the next apply would order and pay for a second storage.
func TestObjectStorageIsRememberedWhenItCannotBeRead(t *testing.T) {
	fake := fakeapi.New(t)
	config := objectStorageConfig(fake, "EU", "0.25", "")
	fake.RefuseAfter("createObjectStorage", "retrieveObjectStorage")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: config, ExpectError: regexp.MustCompile(`(?s)finish the order of the object storage.*403 Forbidden.*The order is placed.*tofu\s+untaint`)},
			{
				PreConfig: func() { fake.Accept() },
				Config:    config, PlanOnly: true, ExpectNonEmptyPlan: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPreRefresh: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(testStorage, plancheck.ResourceActionReplace),
				}},
			},
		},
	})
	if n := fake.Calls()["CancelObjectStorage"]; n != 1 {
		t.Errorf("CancelObjectStorage called %d times, want once: the storage was not in the state", n)
	}
}

// What costs money or erases data must not be done twice because Contabo
// refused to show the result the first time.
func whatCostsMoneyOrDataIsNotRepeated(t *testing.T, start func(*testing.T) *fakeapi.Server) {
	t.Run("add-on and installation of a server", func(t *testing.T) {
		fake := start(t)
		before := instanceConfig(fake, `image_id = "image-1"`)
		after := instanceConfig(fake, "image_id = \"image-2\"\nroot_password = 21\nbackup_add_on = true")
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviders,
			Steps: []resource.TestStep{
				{Config: before},
				{
					PreConfig:   func() { fake.RefuseAfter("reinstallInstance", "retrieveInstance") },
					Config:      after,
					ExpectError: refusal("install the server again"),
				},
				{
					PreConfig: func() { fake.Accept() },
					Config:    after,
					Check: resource.ComposeAggregateTestCheckFunc(
						called(fake, "upgradeInstance", 1), called(fake, "reinstallInstance", 1), called(fake, "createInstance", 1),
						resource.TestCheckResourceAttr(web, "image_id", "image-2"),
						resource.TestCheckResourceAttr(web, "root_password", "21"),
						resource.TestCheckResourceAttr(web, "backup_add_on", "true")),
				},
			},
		})
	})
	t.Run("installation after a refused add-on", func(t *testing.T) {
		fake := start(t)
		after := instanceConfig(fake, "image_id = \"image-2\"\nbackup_add_on = true")
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviders,
			Steps: []resource.TestStep{
				{Config: instanceConfig(fake, `image_id = "image-1"`)},
				{
					PreConfig:   func() { fake.Refuse("upgradeInstance") },
					Config:      after,
					ExpectError: refusal("order the add-ons for the server"),
				},
				{
					// Neither was done, so both are still to do.
					PreConfig: func() { fake.Accept() },
					Config:    after,
					Check: resource.ComposeAggregateTestCheckFunc(
						called(fake, "upgradeInstance", 2), called(fake, "reinstallInstance", 1),
						resource.TestCheckResourceAttr(web, "add_ons.#", "1")),
				},
			},
		})
	})
}

// A resize names the size to reach and not the space to add, so it may be sent
// again when the first answer could not be followed up. It is: the storage still
// reports its old size at the next plan.
func TestAResizeIsAskedForAgainUntilTheStorageHasTheSize(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: objectStorageConfig(fake, "EU", "0.25", "")},
			{
				PreConfig:   func() { fake.RefuseAfter("upgradeObjectStorage", "retrieveObjectStorage") },
				Config:      objectStorageConfig(fake, "EU", "0.5", ""),
				ExpectError: refusal("see the change to the object storage through"),
			},
			{
				PreConfig: func() { fake.Accept() },
				Config:    objectStorageConfig(fake, "EU", "0.5", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					called(fake, "upgradeObjectStorage", 2), called(fake, "createObjectStorage", 1),
					resource.TestCheckResourceAttr(testStorage, "total_purchased_space_tb", "0.5"),
					resource.TestCheckResourceAttr(testStorage, "current_purchased_space_tb", "0.5"),
					func(s *terraform.State) error {
						storage, _ := fake.ObjectStorage(s.RootModule().Resources[testStorage].Primary.ID)
						if storage.TotalPurchasedSpaceTB != 0.5 || storage.Resized == nil || *storage.Resized.TotalPurchasedSpaceTB != 0.5 {
							return fmt.Errorf("the storage has %g TB after being asked for %+v, want 0.5", storage.TotalPurchasedSpaceTB, storage.Resized)
						}
						return nil
					}),
			},
		},
	})
}

// An ordered domain is paid for. An error would mark it to be cancelled and
// ordered again, so a read that is refused afterwards is only a warning.
func TestOrderedDomainIsKeptWhenItCannotBeRead(t *testing.T) {
	fake := fakeapi.New(t)
	config := domainConfig(fake, "example.com", fake.AddDomainHandle("Jane", "Doe"), "")
	fake.RefuseAfter("orderDomain", "retrieveDomain")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: config, ExpectError: refusal("read the domain")}, // from the plan the test makes after the apply
			{
				PreConfig:        func() { fake.Accept() },
				Config:           config,
				ConfigPlanChecks: domainAction("contabo_domain.main", plancheck.ResourceActionNoop),
			},
		},
	})
	wantDomainCommands(t, fake, "cancel example.com")
	if n := fake.Calls()["orderDomain"]; n != 1 {
		t.Errorf("the domain was ordered %d times", n)
	}
}

// Calls that are made only in some situations.
func refusedCallsOfOneAttribute(t *testing.T, start func(*testing.T) *fakeapi.Server) {
	t.Run("default domain handle", func(t *testing.T) {
		fake := start(t)
		const it = "contabo_domain_handle.owner"
		plain, byDefault := handleConfig(fake, "person", "Doe", ""), handleConfig(fake, "person", "Doe", "is_default = true")
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviders,
			Steps: []resource.TestStep{
				{
					PreConfig:   func() { fake.Refuse("setDefaultHandle") },
					Config:      byDefault,
					ExpectError: refusal("make the domain handle the default"),
				},
				{
					// The handle exists although it did not become the default.
					PreConfig:        func() { fake.Accept() },
					Config:           plain,
					ConfigPlanChecks: planned(it, plancheck.ResourceActionReplace),
				},
				{
					PreConfig:   func() { fake.Refuse("setDefaultHandle") },
					Config:      byDefault,
					ExpectError: refusal("make the domain handle the default"),
				},
				{
					PreConfig:        func() { fake.Accept() },
					Config:           byDefault,
					ConfigPlanChecks: planned(it, plancheck.ResourceActionUpdate),
					Check:            resource.TestCheckResourceAttr(it, "is_default", "true"),
				},
			},
		})
	})
	t.Run("power of a server", func(t *testing.T) {
		fake := start(t)
		running, stopped := instanceConfig(fake, `power_state = "running"`), instanceConfig(fake, "power_state = \"stopped\"\nstop_method = \"stop\"")
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviders,
			Steps: []resource.TestStep{
				{Config: running},
				{PreConfig: func() { fake.Refuse("stop") }, Config: stopped, ExpectError: refusal("change the power state of the server")},
				{
					PreConfig: func() { fake.Accept() }, Config: stopped, ConfigPlanChecks: planned(web, plancheck.ResourceActionUpdate),
					Check: resource.TestCheckResourceAttr(web, "status", "stopped"),
				},
				{PreConfig: func() { fake.Refuse("start") }, Config: running, ExpectError: refusal("change the power state of the server")},
				{
					PreConfig: func() { fake.Accept() }, Config: running, ConfigPlanChecks: planned(web, plancheck.ResourceActionUpdate),
					Check: resource.TestCheckResourceAttr(web, "status", "running"),
				},
			},
		})
	})
	t.Run("cancellation of a domain taken back", func(t *testing.T) {
		fake := start(t)
		handle := fake.AddDomainHandle("Jane", "Doe")
		const it = "contabo_domain.main"
		kept, cancelled := domainConfig(fake, "example.com", handle, "cancelled = false"), domainConfig(fake, "example.com", handle, "cancelled = true")
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviders,
			Steps: []resource.TestStep{
				{Config: kept},
				{Config: cancelled},
				{PreConfig: func() { fake.Refuse("revokeCancelDomain") }, Config: kept, ExpectError: refusal("take back the cancellation of the domain")},
				{
					PreConfig: func() { fake.Accept() }, Config: kept, ConfigPlanChecks: planned(it, plancheck.ResourceActionUpdate),
					Check: resource.TestCheckResourceAttr(it, "cancelled", "false"),
				},
			},
		})
	})
	t.Run("transfer of a domain confirmed", func(t *testing.T) {
		fake := start(t)
		fake.AddDomain("example.com", "CA1O1")
		fake.AddPendingTransferOut("example.com")
		config := against(fake) + "resource \"contabo_domain_transfer_out\" \"it\" {\n  domain = \"example.com\"\n  action = \"confirm\"\n}"
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviders,
			Steps: []resource.TestStep{
				{PreConfig: func() { fake.Refuse("confirmDomainTransferOut") }, Config: config, ExpectError: refusal("confirm the transfer of the domain")},
				{PreConfig: func() { fake.Accept() }, Config: config, ConfigPlanChecks: planned("contabo_domain_transfer_out.it", plancheck.ResourceActionCreate)},
			},
		})
	})
	t.Run("a run that is cancelled", func(t *testing.T) {
		for object, operation := range map[string]string{
			"check": "cancelExtCheck", "check_collection": "cancelExtCheckCollection", "remedy": "cancelExtRemedy",
		} {
			fake := start(t)
			template := fake.AddCheckCollectionTemplate("all")
			fake.StallRuns(true)
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{
					{Config: runConfig(fake, object, template, `timeouts { create = "100ms" }`), ExpectError: regexp.MustCompile(`still\s+not\s+done`)},
					{
						PreConfig: func() { fake.Refuse(operation) }, Config: against(fake),
						ExpectError: refusal("cancel the " + strings.ReplaceAll(object, "_", " ")),
					},
					{
						// Still in the state, so it can be cancelled now.
						PreConfig: func() { fake.Accept() }, Config: against(fake),
						Check: called(fake, operation, 2),
					},
				},
			})
		}
	})
}

// Nothing but the answer to the change tells whether Contabo has the new value of
// a secret, because a refresh does not compare it. So only the answer the
// description promises may count.
func TestASecretIsNotRecordedAfterAnUnexpectedAnswer(t *testing.T) {
	fake := fakeapi.New(t)
	config := func(value string) string {
		return against(fake) + asResource("contabo_secret", fmt.Sprintf("\n  name  = \"root\"\n  type  = \"password\"\n  value = %q", value))
	}
	const it = "contabo_secret.it"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: config("First-passw0rd")},
			{
				PreConfig: func() {
					fake.Misanswer("updateSecret", http.StatusFound)
					fake.RefuseAfter("updateSecret", "retrieveSecret")
				},
				Config:      config("Second-passw0rd"),
				ExpectError: regexp.MustCompile(`Error: Could not change the secret`),
			},
			{
				PreConfig:        func() { fake.Accept() },
				Config:           config("Second-passw0rd"),
				ConfigPlanChecks: planned(it, plancheck.ResourceActionUpdate),
				Check:            secretHeld(fake, it, "Second-passw0rd"),
			},
		},
	})
}

// The version says when a new write-only value is to be sent, but it may have been
// set beside a stored value already.
func TestASecretThatBecomesWriteOnlyIsSent(t *testing.T) {
	const it = "contabo_secret.it"
	for name, refuseRead := range map[string]bool{"read back": false, "not read back": true} {
		t.Run(name, func(t *testing.T) {
			fake := fakeapi.New(t)
			config := func(value string) string {
				return against(fake) + asResource("contabo_secret", "\n  name = \"root\"\n  type = \"password\"\n  value_wo_version = 1\n  "+value)
			}
			after := resource.TestStep{Config: config(`value_wo = "Second-passw0rd"`), Check: secretHeld(fake, it, "Second-passw0rd")}
			steps := []resource.TestStep{{Config: config(`value = "First-passw0rd"`)}}
			if refuseRead {
				steps = append(steps, resource.TestStep{
					PreConfig: func() { fake.RefuseAfter("updateSecret", "retrieveSecret") },
					Config:    after.Config, ExpectError: refusal("read the secret after changing it"),
				})
				after.PreConfig = func() { fake.Accept() }
				after.ConfigPlanChecks = planned(it, plancheck.ResourceActionNoop)
			}
			resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: append(steps, after)})
		})
	}
}

func secretHeld(fake *fakeapi.Server, address, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := idOf(s, address)
		if err != nil {
			return err
		}
		if got := fake.SecretValue(id); got != want {
			return fmt.Errorf("Contabo holds %q, want %q", got, want)
		}
		return nil
	}
}

// Contabo reports the names of a domain's name servers but not their addresses, so
// no refresh shows which ones it has.
func TestNameserverAddressesThatMayHaveChangedAreSentAgain(t *testing.T) {
	const it, before, after = "contabo_domain.main", "192.0.2.1", "192.0.2.2"
	unread := func(fake *fakeapi.Server) { fake.RefuseAfter("updateDomain", "retrieveDomain") }
	for name, c := range map[string]struct {
		refuse     func(fake *fakeapi.Server)
		more       string // changed together with the address
		fails      *regexp.Regexp
		wantedNext string
	}{
		"not read back, then taken back":  {unread, "", refusal("change the domain"), before},
		"not read back, then tried again": {unread, "", refusal("change the domain"), after},
		"answered by something else, then taken back": {
			func(fake *fakeapi.Server) { fake.Misanswer("updateDomain", http.StatusFound) }, "",
			regexp.MustCompile(`(?s)Could not change the domain.*302 Found`), before,
		},
		"followed by a refused cancellation, then taken back": {
			func(fake *fakeapi.Server) { fake.Refuse("cancelDomain") }, "cancelled = true", refusal("cancel the domain"), before,
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := fakeapi.New(t)
			handle := fake.AddDomainHandle("Jane", "Doe")
			config := func(address, more string) string {
				return domainConfig(fake, "example.com", handle, fmt.Sprintf(`%s
  nameservers = [{ hostname = "ns1.example.com", ip_v4 = [%q] }, { hostname = "ns2.contabo.net" }]`, more, address))
			}
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{
					{Config: config(before, "")},
					{PreConfig: func() { c.refuse(fake) }, Config: config(after, c.more), ExpectError: c.fails},
					{
						PreConfig: func() { fake.Accept() }, Config: config(c.wantedNext, ""),
						ConfigPlanChecks: domainAction(it, plancheck.ResourceActionUpdate),
						Check:            called(fake, "updateDomain", 2),
					},
					{Config: config(c.wantedNext, ""), PlanOnly: true},
				},
			})
		})
	}
}
