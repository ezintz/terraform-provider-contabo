package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

func init() { pollEvery = 10 * time.Millisecond }

const web = "contabo_instance.web"

func instanceConfig(fake *fakeapi.Server, attributes string) string {
	return against(fake) + "\nresource \"contabo_instance\" \"web\" {\n" + attributes + "\n}\n"
}

func importing(id int64) string {
	return fmt.Sprintf("import {\n  to = %s\n  id = \"%d\"\n}\n", web, id)
}

// sent checks the body of the last call of an operation for the server the
// configuration names "web".
func sent(fake *fakeapi.Server, operation, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := idOf(s, web)
		if err != nil {
			return err
		}
		return sameJSON(operation, fake.InstanceRequest(id, operation), want)
	}
}

func sameJSON(operation, got, want string) error {
	var g, w any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		return err
	}
	if json.Unmarshal([]byte(got), &g) != nil || !reflect.DeepEqual(g, w) {
		return fmt.Errorf("%s was sent %s, want %s", operation, got, want)
	}
	return nil
}

// called checks how often an operation has been called so far.
func called(fake *fakeapi.Server, operation string, want int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if got := fake.Calls()[operation]; got != want {
			return fmt.Errorf("%s was called %d times, want %d", operation, got, want)
		}
		return nil
	}
}

func planned(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(web, action)}}
}

func TestInstanceResource(t *testing.T) {
	fake := fakeapi.New(t)
	var id int64
	sameServer := func(s *terraform.State) error {
		got, err := idOf(s, web)
		if err == nil && got != id {
			err = fmt.Errorf("server was replaced: id %d, was %d", got, id)
		}
		return err
	}
	var second int64

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: instanceConfig(fake, `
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
  private_networking_add_on = true
  extra_storage_add_on = { ssd = ["1x1"] }
  other_add_ons = [{ id = 1019, quantity = 4 }]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) (err error) { id, err = idOf(s, web); return },
					sent(fake, "createInstance", `{"displayName":"web","productId":"V154","region":"US-east","imageId":"image-1",
						"applicationId":"app-1","defaultUser":"root","sshKeys":[11,12],"rootPassword":21,"userData":"#cloud-config",
						"license":"PleskHost","period":12,"addOns":{"privateNetworking":{},"extraStorage":{"ssd":["1x1"]},"addonsIds":[{"id":1019,"quantity":4}]}}`),
					resource.TestCheckResourceAttr(web, "status", "running"),
					resource.TestCheckResourceAttr(web, "power_state", "running"),
					resource.TestCheckResourceAttr(web, "stop_method", "shutdown"),
					resource.TestCheckResourceAttr(web, "display_name", "web"),
					resource.TestCheckResourceAttr(web, "product_id", "V154"),
					resource.TestCheckResourceAttr(web, "product_name", "Cloud VPS 4"),
					resource.TestCheckResourceAttr(web, "product_type", "ssd"),
					resource.TestCheckResourceAttr(web, "region", "US-east"),
					resource.TestCheckResourceAttr(web, "region_name", "European Union"),
					resource.TestCheckResourceAttr(web, "data_center", "European Union 1"),
					resource.TestCheckResourceAttr(web, "image_id", "image-1"),
					resource.TestCheckResourceAttr(web, "application_id", "app-1"),
					resource.TestCheckResourceAttr(web, "default_user", "root"),
					resource.TestCheckResourceAttr(web, "ssh_keys.#", "2"),
					resource.TestCheckResourceAttr(web, "root_password", "21"),
					resource.TestCheckResourceAttr(web, "os_type", "Linux"),
					resource.TestCheckResourceAttrSet(web, "name"),
					resource.TestCheckResourceAttr(web, "tenant_id", "DE"),
					resource.TestCheckResourceAttr(web, "customer_id", "54321"),
					resource.TestCheckResourceAttr(web, "ip_config.v4.ip", "192.0.2.10"),
					resource.TestCheckResourceAttr(web, "ip_config.v4.netmask_cidr", "24"),
					resource.TestCheckResourceAttr(web, "ip_config.v6.gateway", "fe80::1"),
					resource.TestCheckResourceAttr(web, "additional_ips.#", "0"),
					resource.TestCheckResourceAttr(web, "add_ons.#", "0"),
					resource.TestCheckResourceAttr(web, "mac_address", "00:50:56:00:00:01"),
					resource.TestCheckResourceAttr(web, "ram_mb", "8192"),
					resource.TestCheckResourceAttr(web, "cpu_cores", "4"),
					resource.TestCheckResourceAttr(web, "disk_mb", "102400"),
					resource.TestCheckResourceAttr(web, "created_date", "2026-12-01T09:30:00Z"),
					resource.TestCheckResourceAttr(web, "v_host_id", "73395"),
					resource.TestCheckResourceAttr(web, "v_host_number", "1001"),
					resource.TestCheckResourceAttr(web, "v_host_name", "m1001"),
					resource.TestCheckNoResourceAttr(web, "cancel_date"),
					resource.TestCheckNoResourceAttr(web, "error_message"),
					resource.TestCheckNoResourceAttr(web, "gpu_model"),
				),
			},
			{
				ResourceName: web, ImportState: true, ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"root_password", "user_data", "license", "period",
					"private_networking_add_on", "extra_storage_add_on", "other_add_ons"},
			},
			{
				// The name changes without touching the disk. What is taken out
				// of the configuration is no reason to erase anything either.
				Config: instanceConfig(fake, `
  display_name = "web-1"
  product_id   = "V154"`),
				Check: resource.ComposeAggregateTestCheckFunc(sameServer,
					resource.TestCheckResourceAttr(web, "display_name", "web-1"),
					sent(fake, "patchInstance", `{"displayName":"web-1"}`),
					called(fake, "reinstallInstance", 0), called(fake, "upgradeInstance", 0)),
			},
			{
				Config: instanceConfig(fake, `
  display_name  = "web-1"
  product_id    = "V154"
  image_id      = "image-2"
  ssh_keys      = [13]
  root_password = 22
  backup_add_on = true`),
				ConfigPlanChecks: planned(plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(sameServer,
					sent(fake, "reinstallInstance", `{"imageId":"image-2","applicationId":"app-1","defaultUser":"root","sshKeys":[13],"rootPassword":22}`),
					sent(fake, "upgradeInstance", `{"backup":{}}`),
					resource.TestCheckResourceAttr(web, "image_id", "image-2"),
					resource.TestCheckResourceAttr(web, "status", "running"),
					resource.TestCheckResourceAttr(web, "add_ons.#", "1"),
					called(fake, "reinstallInstance", 1), called(fake, "upgradeInstance", 1), called(fake, "cancelInstance", 0)),
			},
			{
				Config:      instanceConfig(fake, "product_id = \"V154\"\nbackup_add_on = false"),
				ExpectError: regexp.MustCompile(`cannot be given back`),
			},
			{
				Config:      instanceConfig(fake, "product_id = \"V154\"\nregion = \"EU\""),
				ExpectError: regexp.MustCompile(`contabo_instance_region_change`),
			},
			{
				Config:           instanceConfig(fake, `product_id = "V155"`),
				ConfigPlanChecks: planned(plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) (err error) { second, err = idOf(s, web); return },
					sent(fake, "createInstance", `{"productId":"V155","period":1}`),
					called(fake, "cancelInstance", 1),
					func(*terraform.State) error {
						if fake.Instance(id).CancelDate.IsZero() {
							return fmt.Errorf("the replaced server was not cancelled")
						}
						return nil
					}),
			},
			{
				// Gone at the end of its term.
				PreConfig:        func() { fake.RemoveInstance(second) },
				Config:           instanceConfig(fake, `product_id = "V155"`),
				ConfigPlanChecks: planned(plancheck.ResourceActionCreate),
			},
		},
	})
	if got := fake.Calls()["cancelInstance"]; got != 2 {
		t.Errorf("cancelInstance called %d times, want a second one when the test destroyed the server", got)
	}
}

func TestInstancePowerState(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: instanceConfig(fake, `power_state = "stopped"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(web, "status", "stopped"), called(fake, "shutdown", 1), called(fake, "stop", 0)),
			},
			{
				// A new installation leaves the server running, so it has to be
				// stopped again.
				Config: instanceConfig(fake, "power_state = \"stopped\"\nimage_id = \"image-2\""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(web, "status", "stopped"), called(fake, "reinstallInstance", 1), called(fake, "shutdown", 2)),
			},
			{
				Config: instanceConfig(fake, `power_state = "running"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(web, "status", "running"), called(fake, "start", 1)),
			},
			{
				Config: instanceConfig(fake, "power_state = \"stopped\"\nstop_method = \"stop\""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(web, "power_state", "stopped"), called(fake, "stop", 1), called(fake, "shutdown", 2)),
			},
		},
	})
}

func TestInstanceThatIgnoresThePowerButton(t *testing.T) {
	fake := fakeapi.New(t)
	id := fake.AddInstance("web")
	fake.IgnoreShutdown(id)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: instanceConfig(fake, "") + importing(id)},
			{
				Config:      instanceConfig(fake, "power_state = \"stopped\"\ntimeouts { update = \"300ms\" }"),
				ExpectError: regexp.MustCompile(`(?s)still not done after\s+300ms.*set\s+stop_method`),
			},
		},
	})
}

// An import must neither erase the disk nor order anything because of values
// Contabo does not report.
func TestImportedInstanceIsLeftAsItIs(t *testing.T) {
	fake := fakeapi.New(t)
	id := fake.AddInstance("web")
	config := `
  display_name  = "web"
  ssh_keys      = [11]
  root_password = %d
  user_data     = "#cloud-config"
  license       = "PleskHost"
  period        = 24
  private_networking_add_on = true
  other_add_ons = [{ id = 1019, quantity = 1 }]`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config:           instanceConfig(fake, fmt.Sprintf(config, 21)) + importing(id),
				ConfigPlanChecks: planned(plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(web, "root_password", "21"),
					called(fake, "reinstallInstance", 0), called(fake, "upgradeInstance", 0), called(fake, "createInstance", 0)),
			},
			{
				// From then on a new value is acted on.
				Config: instanceConfig(fake, fmt.Sprintf(config, 22)),
				Check:  called(fake, "reinstallInstance", 1),
			},
			{
				// New keys set without installing again must not lead to an
				// installation either.
				PreConfig: func() {
					fake.ChangeInstance(id, func(i *contabo.InstanceResponse) { i.SshKeys = []int64{99} })
				},
				Config:   instanceConfig(fake, fmt.Sprintf(config, 22)),
				PlanOnly: true,
			},
		},
	})
}

func TestInstanceWhoseInstallationFails(t *testing.T) {
	for name, c := range map[string]struct {
		passes []contabo.InstanceStatus
		want   string
	}{
		"error":   {[]contabo.InstanceStatus{contabo.InstanceStatusInstalling, contabo.InstanceStatusError}, `(?s)status "error".*tofu\s+untaint`},
		"timeout": {[]contabo.InstanceStatus{contabo.InstanceStatusPendingPayment}, `(?s)still not done after 300ms.*pending_payment.*tofu\s+untaint`},
	} {
		t.Run(name, func(t *testing.T) {
			fake := fakeapi.New(t)
			fake.NextInstancePasses(c.passes...)
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{{
					Config:      instanceConfig(fake, "timeouts { create = \"300ms\" }"),
					ExpectError: regexp.MustCompile(c.want),
				}},
			})
			// The server was saved to the state, or the test could not have
			// cancelled it.
			if got := fake.Calls()["cancelInstance"]; got != 1 {
				t.Errorf("cancelInstance called %d times, want once", got)
			}
		})
	}
}

func TestInstanceCancelledInThePanelCanBeDestroyed(t *testing.T) {
	fake := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: instanceConfig(fake, "")},
			{
				PreConfig: func() {
					fake.ChangeInstance(1001, func(i *contabo.InstanceResponse) { i.CancelDate.Time = time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC) })
				},
				Config: instanceConfig(fake, ""),
				Check:  resource.TestCheckResourceAttr(web, "cancel_date", "2027-03-01"),
			},
		},
	})
}

func TestInstanceRejectsWrongValuesBeforeAnyCall(t *testing.T) {
	fake := fakeapi.New(t)
	var steps []resource.TestStep
	for _, wrong := range []string{`region = "Mars"`, `period = 6`, `default_user = "bob"`, `power_state = "off"`, `stop_method = "kill"`,
		`license = "cPanel7"`, `image_id = ""`} {
		steps = append(steps, resource.TestStep{Config: instanceConfig(fake, wrong), ExpectError: regexp.MustCompile(`Invalid Attribute Value`)})
	}
	steps = append(steps, resource.TestStep{
		Config:      against(fake) + `resource "contabo_instance_password_reset" "x" { instance_id = 1 }`,
		ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
	})
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: steps})
	if calls := fake.Calls(); len(calls) != 0 {
		t.Errorf("Contabo was called for an invalid configuration: %v", calls)
	}
}

func TestInstanceCommands(t *testing.T) {
	fake := fakeapi.New(t)
	id := fake.AddInstance("web")
	config := func(run int) string {
		return against(fake) + fmt.Sprintf(`
resource "contabo_instance_restart" "r" {
  instance_id = %[1]d
  triggers    = { run = %[2]d }
}
resource "contabo_instance_rescue" "r" {
  instance_id   = %[1]d
  root_password = 21
  ssh_keys      = [11]
  user_data     = "#cloud-config"
  triggers      = { run = %[2]d }
}
resource "contabo_instance_password_reset" "r" {
  instance_id   = %[1]d
  root_password = 22
  triggers      = { run = %[2]d }
}
resource "contabo_instance_region_change" "r" {
  instance_id = %[1]d
  region      = "US-east"
  method      = "installation"
  triggers    = { run = %[2]d }
}`, id, run)
	}
	each := func(times int) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			called(fake, "restart", times), called(fake, "rescue", times),
			called(fake, "resetPasswordAction", times), called(fake, "requestRegionChange", times))
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: config(1),
				Check: resource.ComposeAggregateTestCheckFunc(each(1),
					resource.TestCheckResourceAttr("contabo_instance_region_change.r", "ticket_number", "123456"),
					func(*terraform.State) error {
						for operation, want := range map[string]string{
							"rescue":              `{"rootPassword":21,"sshKeys":[11],"userData":"#cloud-config"}`,
							"resetPassword":       `{"rootPassword":22}`,
							"requestRegionChange": `{"region":"US-east","method":"installation"}`,
						} {
							if err := sameJSON(operation, fake.InstanceRequest(id, operation), want); err != nil {
								return err
							}
						}
						return nil
					}),
			},
			{Config: config(1), PlanOnly: true},
			{Config: config(2), Check: each(2)},
		},
	})
	if got := fake.Calls()["restart"]; got != 2 {
		t.Errorf("restart called %d times; destroying the resource must not restart the server", got)
	}
}

func TestInstanceDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	fake.MaxPageSize = 2
	for _, name := range []string{"web-1", "web-2", "db-1", "web-3"} {
		fake.AddInstance(name)
	}
	id := fake.AddInstance("japan")
	fake.ChangeInstance(id, func(i *contabo.InstanceResponse) {
		i.Region, i.Status = "JPN", contabo.InstanceStatusStopped
		i.SshKeys = []int64{11}
		i.AddOns = []contabo.AddOnResponse{{Id: 1019, Quantity: 2}}
		i.AdditionalIps = []contabo.AdditionalIp{{V4: contabo.IpV43{Ip: "192.0.2.77", NetmaskCidr: 32, Gateway: "192.0.2.1"}}}
	})
	const one, all, check = "data.contabo_instance.one", "data.contabo_instances.all", "data.contabo_instance_region_change_check"
	const product = "data.contabo_instance_products.p"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config: against(fake) + fmt.Sprintf(`
data "contabo_instance" "one" { id = %[1]d }
data "contabo_instances" "all" {}
data "contabo_instances" "web" { display_name = "web" }
data "contabo_instances" "every_filter" {
  name          = "vmd"
  display_name  = "japan"
  data_center   = "European Union 1"
  region        = "JPN"
  instance_ids  = [1001, %[1]d]
  status        = "stopped"
  product_ids   = ["V1", "V153"]
  add_on_ids    = [5, 1019]
  product_types = ["ssd"]
  ip_config     = true
  suspended     = false
  search        = "japan"
  customer_id   = "54321"
  tenant_id     = "DE"
}
data "contabo_instance_products" "p" { instance_id = %[1]d }
data "contabo_instance_region_change_check" "yes" { instance_id = 1001 }
data "contabo_instance_region_change_check" "no" { instance_id = %[1]d }
`, id),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(one, "display_name", "japan"),
				resource.TestCheckResourceAttr(one, "status", "stopped"),
				resource.TestCheckResourceAttr(one, "ssh_keys.0", "11"),
				resource.TestCheckResourceAttr(one, "add_ons.0.quantity", "2"),
				resource.TestCheckResourceAttr(one, "additional_ips.0.v4.ip", "192.0.2.77"),
				resource.TestCheckNoResourceAttr(one, "cancel_date"),
				resource.TestCheckResourceAttr(all, "instances.#", "5"),
				resource.TestCheckResourceAttr(all, "instances.4.display_name", "japan"),
				resource.TestCheckResourceAttr("data.contabo_instances.web", "instances.#", "3"),
				resource.TestCheckResourceAttr("data.contabo_instances.every_filter", "instances.#", "1"),
				resource.TestCheckResourceAttr(product, "products.0.product_id", "V154"),
				resource.TestCheckResourceAttr(product, "products.0.offer_id", "848"),
				resource.TestCheckResourceAttr(product, "products.0.vs_price", "4.99"),
				resource.TestCheckResourceAttr(product, "products.0.price_difference_without_storage_extension", "4.02"),
				resource.TestCheckNoResourceAttr(product, "products.0.vs_original_price"),
				resource.TestCheckResourceAttr(product, "products.0.required_confirmations.0", "ip_change"),
				resource.TestCheckResourceAttr(check+".yes", "allowed", "true"),
				resource.TestCheckResourceAttr(check+".yes", "errors.#", "0"),
				resource.TestCheckResourceAttr(check+".no", "allowed", "false"),
				resource.TestCheckResourceAttr(check+".no", "errors.1", "region_locked"),
			),
		}},
	})
}

func TestInstanceDataSourcesFailForAnUnknownServer(t *testing.T) {
	fake := fakeapi.New(t)
	var steps []resource.TestStep
	for config, want := range map[string]string{
		`data "contabo_instance" "gone" { id = 42 }`:                              `Could not read the server`,
		`data "contabo_instance_region_change_check" "gone" { instance_id = 42 }`: `Could not check whether`,
	} {
		steps = append(steps, resource.TestStep{Config: against(fake) + config, ExpectError: regexp.MustCompile(want)})
	}
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: steps})
}

// The stand-in cannot answer with an empty cancel date, because the format
// "date" in Contabo's description excludes it.
func TestAMissingCancelDateIsReadAsNotCancelled(t *testing.T) {
	for _, missing := range []string{`""`, `null`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"data":[{"instanceId":7,"displayName":"\"cancelDate\":null","cancelDate": %s}]}`, missing)
		}))
		defer srv.Close()
		plain, err := contabo.NewClientWithResponses(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := readInstance(t.Context(), plain, 7); err == nil {
			t.Error("the generated client reads an empty date now; toleratingNoCancelDate is no longer needed")
		}
		got, err := readInstance(t.Context(), toleratingNoCancelDate(plain), 7)
		if err != nil {
			t.Fatal(err)
		}
		if state := instanceFromAPI(got); !state.CancelDate.IsNull() || got.DisplayName != `"cancelDate":null` {
			t.Errorf("cancel date %s became %v, display name %s", missing, state.CancelDate, got.DisplayName)
		}
	}
}
