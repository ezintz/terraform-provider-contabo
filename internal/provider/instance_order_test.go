package provider

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

var (
	orderLost      = lostAnswers{method: http.MethodPost, path: regexp.MustCompile(`^/v1/compute/instances$`), status: http.StatusBadGateway, times: 1}
	addOnLost      = lostAnswers{method: http.MethodPost, path: regexp.MustCompile(`/upgrade$`), status: http.StatusBadGateway, times: 1}
	orderNotKnown  = regexp.MustCompile(`(?s)Could\s+not\s+order\s+the\s+server.*502.*may\s+have\s+accepted\s+the\s+order`)
	orderStillOpen = regexp.MustCompile(`(?s)not\s+known\s+whether.*server\s+was\s+ordered.*tofu\s+import.*CONTABO_ORDER_AGAIN=[0-9a-f-]{36}`)
)

// ordersOnce runs steps and then checks that Contabo got one order or, for
// "upgradeInstance", one for add-ons.
func ordersOnce(t *testing.T, fake *fakeapi.Server, operation string, steps ...resource.TestStep) {
	t.Helper()
	defer func() {
		if n := fake.Calls()[operation]; n != 1 {
			t.Errorf("%s was called %d times, want once", operation, n)
		}
	}()
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviders, Steps: steps})
}

func TestAServerWhoseOrderLostItsAnswerIsFoundInTheAuditLog(t *testing.T) {
	for name, status := range map[string]int{"gateway error": http.StatusBadGateway, "broken connection": 0} {
		t.Run(name, func(t *testing.T) {
			fake := fakeapi.New(t)
			lost := orderLost
			lost.status = status
			lost.before(t, fake)
			ordersOnce(t, fake, "createInstance",
				resource.TestStep{
					Config: instanceConfig(fake, `display_name = "web"`),
					Check: resource.ComposeAggregateTestCheckFunc(
						resource.TestCheckResourceAttr(web, "id", fmt.Sprint(theServer)),
						resource.TestCheckResourceAttr(web, "status", "running"),
						resource.TestCheckResourceAttr(web, "product_id", "V153")),
				},
				resource.TestStep{Config: instanceConfig(fake, `display_name = "web"`), PlanOnly: true},
			)
		})
	}
}

// The commands are the ones the error names.
func TestALostOrderWithoutATraceIsNotRepeated(t *testing.T) {
	t.Parallel() // the real provider looks for a whole minute
	fake := fakeapi.New(t)
	fake.HideOrders(true)
	orderLost.before(t, fake)
	w := newWorkspace(t, fake)
	w.write("main.tf", `
terraform {
  required_providers {
    contabo = { source = "ezintz/contabo" }
  }
}

provider "contabo" {
  client_id     = var.contabo_client_id
  client_secret = var.contabo_client_secret
  api_user      = var.contabo_user
  api_password  = var.contabo_password
}

resource "contabo_instance" "web" {
  display_name  = "web"
  user_data     = "#cloud-config"
  backup_add_on = true
}
`)
	w.run("init")
	refuses := func(want *regexp.Regexp, args ...string) {
		t.Helper()
		if out, code := w.try(args...); code == 0 || !want.MatchString(strings.ReplaceAll(out, "│", "")) {
			t.Errorf("tofu %v: exit code %d, want an error like %s\n%s", args, code, want, out)
		}
	}
	refuses(orderNotKnown, "apply", "-auto-approve")
	refuses(orderStillOpen, "plan")
	refuses(orderStillOpen, "apply", "-auto-approve")
	refuses(orderStillOpen, "apply", "-auto-approve", "-refresh=false")
	refuses(orderStillOpen, "destroy", "-auto-approve")

	w.run("state", "rm", web)
	w.run("import", web, fmt.Sprint(theServer))
	w.run("apply", "-auto-approve")
	if plan := w.plan(); len(plan.dangers)+len(plan.changes) > 0 {
		t.Errorf("still plans %v and %v", plan.dangers, plan.changes)
	}
	calls := fake.Calls()
	for operation, want := range map[string]int{"createInstance": 1, "reinstallInstance": 0, "upgradeInstance": 0, "cancelInstance": 0} {
		if calls[operation] != want {
			t.Errorf("%s was called %d times, want %d", operation, calls[operation], want)
		}
	}
}

func TestALateEntryNamesTheOrderedServer(t *testing.T) {
	fake := fakeapi.New(t)
	fake.HideOrders(true)
	orderLost.before(t, fake)
	config := instanceConfig(fake, `display_name = "web"`)
	ordersOnce(t, fake, "createInstance",
		resource.TestStep{Config: config, ExpectError: orderNotKnown},
		resource.TestStep{
			PreConfig: func() {
				fake.AddAudit("/v1/compute/instances/audits", "CREATED",
					map[string]any{"instanceId": theServer, "requestId": fake.InstanceRequestID(theServer, "createInstance")}, nil)
			},
			Config:      config,
			ExpectError: regexp.MustCompile(fmt.Sprintf(`(?s)server\s+%d.*tofu\s+state\s+rm`, theServer)),
		},
		forgotten(t, fake),
	)
}

func TestAnOrderThatNeverArrivedIsSentAgainOnRequest(t *testing.T) {
	fake := fakeapi.New(t)
	lost := orderLost
	lost.undelivered = true
	lost.before(t, fake)
	config := instanceConfig(fake, `display_name = "web"`)
	ordersOnce(t, fake, "createInstance",
		resource.TestStep{Config: config, ExpectError: orderNotKnown},
		resource.TestStep{
			PreConfig: func() { t.Setenv(orderAgainEnv, noted(t)) },
			Config:    config,
			Check:     resource.TestCheckResourceAttr(web, "id", fmt.Sprint(theServer)),
		},
	)
}

// forgotten empties the state, so that the test can end.
func forgotten(t *testing.T, fake *fakeapi.Server) resource.TestStep {
	return resource.TestStep{PreConfig: func() { t.Setenv(orderAgainEnv, noted(t)) }, Config: against(fake)}
}

// noted is the request id of the lost order, which only the gateway has seen.
func noted(t *testing.T) string {
	t.Helper()
	id := lastLostRequestID.Load()
	if id == nil {
		t.Fatal("no answer was lost")
	}
	return *id
}

func TestAFailedLoginLeavesNoOrderOpen(t *testing.T) {
	fake := fakeapi.New(t)
	good := instanceConfig(fake, `display_name = "web"`)
	bad := regexp.MustCompile(`api_password  = "[^"]*"`).ReplaceAllString(good, `api_password  = "wrong"`)
	ordersOnce(t, fake, "createInstance",
		resource.TestStep{Config: bad, ExpectError: regexp.MustCompile(`login\s+refused`)},
		resource.TestStep{Config: good, Check: resource.TestCheckResourceAttr(web, "id", fmt.Sprint(theServer))},
	)
}

func TestAnAddOnWhoseOrderLostItsAnswerIsOrderedOnce(t *testing.T) {
	fake := fakeapi.New(t)
	addOnLost.before(t, fake)
	ordersOnce(t, fake, "upgradeInstance",
		resource.TestStep{Config: instanceConfig(fake, ``)},
		resource.TestStep{
			Config: instanceConfig(fake, `backup_add_on = true`),
			Check:  resource.TestCheckResourceAttr(web, "backup_add_on", "true"),
		},
	)
}

func TestALostAddOnOrderWithoutATraceIsNotRepeated(t *testing.T) {
	fake := fakeapi.New(t)
	fake.HideOrders(true)
	addOnLost.before(t, fake)
	config := instanceConfig(fake, `backup_add_on = true`)
	open := regexp.MustCompile(`(?s)not\s+known\s+whether\s+add-ons.*CONTABO_ORDER_AGAIN=[0-9a-f-]{36}`)
	ordersOnce(t, fake, "upgradeInstance",
		resource.TestStep{Config: instanceConfig(fake, ``)},
		resource.TestStep{Config: config, ExpectError: regexp.MustCompile(`(?s)order\s+the\s+add-ons.*502`)},
		resource.TestStep{Config: config, ExpectError: open},
		// Something else can still be changed meanwhile.
		resource.TestStep{Config: instanceConfig(fake, `display_name = "other"`)},
		resource.TestStep{
			PreConfig: func() {
				fake.AddAudit("/v1/compute/instances/audits", "UPDATED",
					map[string]any{"instanceId": theServer, "requestId": fake.InstanceRequestID(theServer, "upgradeInstance")}, nil)
			},
			Config: config,
			Check:  resource.TestCheckResourceAttr(web, "backup_add_on", "true"),
		},
	)
}

func TestAnAddOnOrderThatNeverArrivedIsSentAgainOnRequest(t *testing.T) {
	fake := fakeapi.New(t)
	lost := addOnLost
	lost.undelivered = true
	lost.before(t, fake)
	config := instanceConfig(fake, `backup_add_on = true`)
	ordersOnce(t, fake, "upgradeInstance",
		resource.TestStep{Config: instanceConfig(fake, ``)},
		resource.TestStep{Config: config, ExpectError: regexp.MustCompile(`(?s)order\s+the\s+add-ons.*502`)},
		resource.TestStep{
			PreConfig: func() { t.Setenv(orderAgainEnv, noted(t)) },
			Config:    config,
			Check:     sent(fake, "upgradeInstance", `{"backup":{}}`),
		},
	)
}
