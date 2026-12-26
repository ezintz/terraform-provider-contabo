package provider

import (
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

var migrateFrom = flag.String("migrate-from", "", "version of Contabo's own provider, such as 0.1.44, to begin the migration with; "+
	"it is downloaded from the OpenTofu registry")

// The first two tests here carry out docs/guides/migration.md with the example files
// it shows, through the same commands a user types. A wrong step in it could
// make somebody cancel a server, so change the guide and the tests together.

// TestMigrationImports begins with objects that this provider made and then
// forgot, so that it needs no network.
func TestMigrationImports(t *testing.T) {
	fake := fakeapi.New(t)
	w := newWorkspace(t, fake)
	after := migrationExamples(t, "after")
	w.write("main.tf", importBlocks.ReplaceAllString(after, ""))
	w.run("init")
	w.run("apply", "-auto-approve")
	migrate(t, w, fake, after, nil)
}

// TestMigrationFromContabosProvider begins with Contabo's own provider.
func TestMigrationFromContabosProvider(t *testing.T) {
	if *migrateFrom == "" {
		t.Skip("downloads Contabo's provider; run `make test-migration`")
	}
	fake := fakeapi.New(t)
	w := newWorkspace(t, fake)
	pin := func(config string) string {
		const source = `source = "contabo/contabo"`
		if !strings.Contains(config, source) {
			t.Fatal("the example does not name Contabo's provider")
		}
		return strings.Replace(config, source, source+"\n      version = \""+*migrateFrom+"\"", 1)
	}
	before, after := pin(migrationExamples(t, "before")), migrationExamples(t, "after")
	before += `
data "contabo_tag" "production" {
  id = contabo_tag.production.id
}
`
	w.write("main.tf", before)
	w.run("init")
	w.run("apply", "-auto-approve")

	t.Run("without tofu state rm", func(t *testing.T) {
		w := w.in(t)
		ids, calls := w.ids(), fake.Calls()
		refused := func(what string) {
			t.Helper()
			w.run("init")
			if out, code := w.try("plan"); code == 0 || !strings.Contains(out, "Unable to Read Previously Saved State") {
				t.Errorf("%s: the plan has to fail on the state of the other provider; exit code %d\n%s", what, code, out)
			}
		}
		w.write("main.tf", withRealIDs(t, after, ids))
		refused("another source")
		w.run("state", "replace-provider", "-auto-approve", "contabo/contabo", "ezintz/contabo")
		refused("tofu state replace-provider")
		onlyRead(t, calls, fake.Calls())
	})

	t.Run("a resource left to Contabo's provider", func(t *testing.T) {
		// The guide does this with a bucket. The fake API has no S3 service in
		// which one could be made, so a tag stands in for it.
		w := w.in(t)
		const left = "contabo_tag.left"
		tag := "\nresource \"contabo_tag\" \"left\" {\n  name  = \"left\"\n  color = \"#0A78C3\"\n}\n"
		w.write("main.tf", before+tag)
		w.run("apply", "-auto-approve", "-target="+left)
		ids, calls := w.ids(), fake.Calls()
		moved := slices.DeleteFunc(strings.Fields(w.run("state", "list")), func(address string) bool { return address == left })
		w.run(append([]string{"state", "rm"}, moved...)...)

		config := strings.Replace(after, readExample(t, "provider/after.tf"), pin(readExample(t, "bucket/providers.tf")), 1)
		w.write("main.tf", withRealIDs(t, config, ids)+strings.Replace(tag, "{\n", "{\n  provider = contabo-official\n", 1))
		w.run("init")
		plan := w.plan()
		if len(plan.dangers) > 0 || plan.changes[left] != nil || plan.imports != len(importTarget.FindAllString(config, -1)) {
			t.Errorf("creates, replaces or destroys %v, changes %v, imports %d\n%s", plan.dangers, plan.changes, plan.imports, plan.text)
		}
		onlyRead(t, calls, fake.Calls())
	})

	t.Run("what the guide warns of", func(t *testing.T) { contabosProviderTraps(t, pin) })

	login := filepath.Join(w.home, ".cache/contabo/terraform/token")
	if _, err := os.Stat(login); err != nil {
		t.Errorf("the guide says that Contabo's provider leaves its login behind: %v", err)
	}
	// What the guide says comes back after every apply.
	migrate(t, w, fake, after, map[string][]string{
		"contabo_firewall.web":          {"rules"},
		"contabo_object_storage.backup": {"region"},
	})
	if _, err := os.Stat(login); !os.IsNotExist(err) {
		t.Errorf("the login of Contabo's provider is still there after step 8: %v", err)
	}
}

// contabosProviderTraps shows that Contabo's provider does what the guide says of
// it. It has objects of its own, because some of them end up in a state from which
// no migration should start.
func contabosProviderTraps(t *testing.T, pin func(string) string) {
	fake := fakeapi.New(t)
	w := newWorkspace(t, fake)
	const loose = `
resource "contabo_firewall" "loose" {
  name   = "loose"
  status = "active"
  rules {
    inbound {
      protocol   = "tcp"
      dest_ports = ["25"]
      src_cidr {
        ipv4 = ["0.0.0.0/0"]
      }
    }
  }
}
`
	config := pin(migrationExamples(t, "before")) + loose
	w.write("main.tf", config)
	w.run("init")
	w.run("apply", "-auto-approve")
	if n := fake.Calls()["upgradeInstance"]; n != 1 {
		t.Errorf("the private networking add-on was ordered %d times, want once", n)
	}
	if rules := fake.FirewallRules(w.ids()["contabo_firewall.loose"]); len(rules) != 0 {
		t.Errorf("a rule without action and status was sent: %v", rules)
	}

	for resource, call := range map[string]string{
		"contabo_instance.web":          "cancelInstance",
		"contabo_object_storage.backup": "CancelObjectStorage",
	} {
		if out, code := w.try("destroy", "-auto-approve", "-target="+resource); code == 0 || fake.Calls()[call] != 0 {
			t.Errorf("destroying %s: exit code %d, %s called %d times, want an error and no call\n%s", resource, code, call, fake.Calls()[call], out)
		}
	}

	w.run("apply", "-auto-approve") // brings back what the destroys above did take away
	installed := fake.Calls()["reinstallInstance"]
	w.write("main.tf", strings.Replace(config, "#cloud-config", "#cloud-config\\n", 1))
	if out := w.run("apply", "-auto-approve"); fake.Calls()["reinstallInstance"] != installed+1 || strings.Contains(out, "Warning") {
		t.Errorf("another user_data has to install the server again without a warning; installed %d times\n%s", fake.Calls()["reinstallInstance"]-installed, out)
	}
}

var (
	importBlocks = regexp.MustCompile(`(?s)\nimport \{.*?\n\}\n`)
	importTarget = regexp.MustCompile(`(to = )(\S+)(\n  id = )"[^"]*"`)
)

// migrate follows the guide from the point where the objects exist and are in
// the state, and checks at every step what the guide says will be seen. unsettled
// are the changes the old configuration plans however often it is applied.
func migrate(t *testing.T, w workspace, fake *fakeapi.Server, after string, unsettled map[string][]string) {
	t.Helper()
	const backup = "before-migration.tfstate"
	startsSettled := func(when string) {
		t.Helper()
		plan := w.plan()
		if len(plan.dangers) > 0 || !maps.EqualFunc(plan.changes, unsettled, slices.Equal) {
			t.Errorf("%s, the old configuration plans %v and changes %v, want only %v\n%s", when, plan.dangers, plan.changes, unsettled, plan.text)
		}
	}
	startsSettled("before the migration")
	old, ids := w.read("main.tf"), w.ids()
	w.follow("## 2. Save the state and the configuration")
	managed := strings.Fields(w.run("state", "list"))
	number, err := strconv.ParseInt(ids["contabo_instance.web"], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	held := func() any {
		values := map[string]string{}
		for _, address := range []string{"contabo_secret.root", "contabo_secret.laptop"} {
			id, _ := strconv.ParseInt(ids[address], 10, 64)
			values[address] = fake.SecretValue(id)
		}
		return []any{values, spelledAlike(t, fake.FirewallRules(ids["contabo_firewall.web"]))}
	}
	server, heldBefore, calls := fake.Instance(number), held(), fake.Calls()

	after = withRealIDs(t, after, ids)
	wanted := map[string]string{}
	for _, block := range importTarget.FindAllStringSubmatch(after, -1) {
		wanted[block[2]] = ids[block[2]]
	}
	replace := func(from, to string) string {
		t.Helper()
		if strings.Count(after, from) != 1 {
			t.Fatalf("%q is not in the examples exactly once", from)
		}
		return strings.Replace(after, from, to, 1)
	}
	const region = "region        = \"EU\"\n"
	otherProduct := replace(`"V153"`, `"V154"`)

	w.run(append([]string{"state", "rm"}, managed...)...)
	for _, mistake := range []struct{ what, config, seen string }{
		{"another product", otherProduct, `(?i)instance cannot be destroyed`},
		{"another product and no prevent_destroy", strings.ReplaceAll(otherProduct, "prevent_destroy = true", "prevent_destroy = false"),
			`(?s)must be replaced.*[1-9] to destroy.*will be cancelled and another one ordered`},
		{"another image", replace("= contabo_image.alpine.id", `= "another"`), `will be installed again and lose its data`},
		{"no import block for the server", replace("\nimport {\n  to = contabo_instance.web\n  id = "+strconv.Quote(ids["contabo_instance.web"])+"\n}\n", ""),
			`(?s)contabo_instance.web will be created.*[1-9] to add`},
		{"a period that is not sold", replace(region, region+"  period = 6\n"), `(?s)Invalid Attribute Value.*period`},
		{"another port", replace(`["22"]`, `["23"]`), `(?s)- "22",.*\+ "23",`},
		{"an address that is not a range", replace(`"203.0.113.7/32"`, `"203.0.113.7"`), `Not an address range`},
	} {
		w.write("main.tf", mistake.config)
		w.run("init")
		if out, _ := w.try("plan"); !regexp.MustCompile(mistake.seen).MatchString(out) {
			t.Errorf("%s: the plan does not show %q:\n%s", mistake.what, mistake.seen, out)
		}
	}

	check := func() {
		t.Helper()
		w.write("main.tf", after)
		w.run("init")
		text := w.follow("## 6. Check the plan")
		plan := w.savedPlan(text)
		if len(plan.dangers) > 0 {
			t.Fatalf("the migration plans %v\n%s", plan.dangers, plan.text)
		}
		announced := map[string][]string{
			"contabo_instance.web":  {"private_networking_add_on", "root_password", "user_data"},
			"contabo_secret.root":   {"value"},
			"contabo_secret.laptop": {"value"},
			"contabo_firewall.web":  {"rules"},
		}
		for address, arguments := range plan.changes {
			for _, argument := range arguments {
				if !slices.Contains(announced[address], argument) {
					t.Errorf("the migration changes %s of %s, which the guide does not mention\n%s", argument, address, plan.text)
				}
			}
		}
		if rules := plan.firewallRules; !reflect.DeepEqual(rules[0], rules[1]) {
			t.Errorf("the migration changes what the firewall lets through:\nbefore %v\nafter  %v", rules[0], rules[1])
		}
		summary := fmt.Sprintf("Plan: %d to import, 0 to add, %d to change, 0 to destroy.", len(wanted), len(plan.changes))
		if plan.imports != len(wanted) || !strings.Contains(plan.text, summary) {
			t.Errorf("%d of %d objects are imported, want %q\n%s", plan.imports, len(wanted), summary, plan.text)
		}
		if shown := importedFrom(plan.text); !maps.Equal(shown, wanted) {
			t.Errorf("the commands of the guide show the imports %v, want %v\n%s", shown, wanted, plan.text)
		}
		if strings.Contains(plan.text, "installed again") || !strings.Contains(plan.text, "taken over unchecked") {
			t.Errorf("not the warnings the guide describes:\n%s", plan.text)
		}
	}
	check()

	// The way back, open until the apply.
	w.write("main.tf", old)
	if out, code := w.try("state", "push", backup); code == 0 {
		t.Errorf("the backup is older than the state, so it should need -force:\n%s", out)
	}
	w.follow("### Going back")
	if again := strings.Fields(w.run("state", "list")); !slices.Equal(again, managed) {
		t.Fatalf("the backup brought back %v, want %v", again, managed)
	}
	startsSettled("after going back")
	w.run(append([]string{"state", "rm"}, managed...)...)

	check()
	onlyRead(t, calls, fake.Calls())
	if out := w.follow("## 7. Apply it"); !strings.Contains(out, "No changes.") {
		t.Errorf("the plan after the migration, with the import blocks still there, is not empty:\n%s", out)
	}
	made := fake.Calls()
	delete(made, "updateSecret") // the values, sent once more
	delete(made, "putFirewall")  // the rules, spelled another way
	onlyRead(t, calls, made)
	if now := fake.Instance(number); !reflect.DeepEqual(now, server) {
		t.Errorf("the server changed:\nbefore %+v\nafter  %+v", server, now)
	}
	if now := held(); !reflect.DeepEqual(now, heldBefore) {
		t.Errorf("the values of the secrets or the rules of the firewall changed:\nbefore %v\nafter  %v", heldBefore, now)
	}

	for argument, seen := range map[string]string{
		`period = 12`:           `(?i)instance cannot be destroyed`,
		`license = "PleskHost"`: `(?i)instance cannot be destroyed`,
	} {
		w.write("main.tf", importBlocks.ReplaceAllString(replace(region, region+"  "+argument+"\n"), ""))
		if out, _ := w.try("plan"); !regexp.MustCompile(seen).MatchString(out) {
			t.Errorf("adding %s after the migration does not show %q:\n%s", argument, seen, out)
		}
	}

	w.write("main.tf", importBlocks.ReplaceAllString(after, ""))
	if out, code := w.try("plan", "-detailed-exitcode"); code != 0 {
		t.Errorf("a plan without the import blocks is not empty; exit code %d\n%s", code, out)
	}

	password := w.withPassword()
	if !slices.Contains(password, planFile) || !slices.Contains(password, backup) {
		t.Errorf("the guide warns of passwords in %s and %s, but they are in %v", planFile, backup, password)
	}
	w.follow("## 8. Delete the copies")
	if left := w.withPassword(); !slices.Equal(left, []string{"terraform.tfstate"}) {
		t.Errorf("after deleting the copies, the root password is in %v, want only the state itself", left)
	}
}

// TestMigrationShowsAWrongID imports the wrong one of two secrets that look alike.
// The summary of that plan is the one of a good plan, so the guide has to make
// the id visible.
func TestMigrationShowsAWrongID(t *testing.T) {
	fake := fakeapi.New(t)
	mine, other := fake.AddSecret("root", "password", "Mine!Passw0rd"), fake.AddSecret("root", "password", "Other!Passw0rd")
	w := newWorkspace(t, fake)
	w.write("main.tf", readExample(t, "provider/after.tf")+fmt.Sprintf(`
resource "contabo_secret" "root" {
  name  = "root"
  type  = "password"
  value = "Mine!Passw0rd"
}

import {
  to = contabo_secret.root
  id = "%d"
}
`, other))
	w.run("init")
	out := w.follow("## 6. Check the plan")
	if !strings.Contains(out, "Plan: 1 to import, 0 to add, 1 to change, 0 to destroy.") {
		t.Errorf("the summary gives the mistake away, so the guide need not warn of it:\n%s", out)
	}
	if got, list := importedFrom(out)["contabo_secret.root"], strconv.FormatInt(mine, 10); got == list || got != strconv.FormatInt(other, 10) {
		t.Errorf("the commands of the guide show the id %q, want %d, which is not the %s of the reader's list:\n%s", got, other, list, out)
	}
	w.follow("## 7. Apply it")
	if got := fake.SecretValue(other); got != "Mine!Passw0rd" {
		t.Errorf("the other secret holds %q; the guide says that it is overwritten", got)
	}
}

// TestMigrationWithoutAnyChange imports a server whose configuration says only
// what Contabo reports, so that nothing is updated in step 7.
func TestMigrationWithoutAnyChange(t *testing.T) {
	fake := fakeapi.New(t)
	id := fake.AddInstance("web")
	image := *fake.Instance(id).ImageId
	w := newWorkspace(t, fake)
	write := func(w workspace, name, more string) {
		w.write("main.tf", readExample(t, "provider/after.tf")+fmt.Sprintf(`
resource "contabo_instance" "web" {
  display_name = %q
  product_id   = "V153"
  region       = "EU"
  image_id     = %q
  %s
}

import {
  to = contabo_instance.web
  id = "%d"
}
`, name, image, more, id))
	}
	write(w, "web", "")
	w.run("init")
	out := w.follow("## 6. Check the plan")
	if !strings.Contains(out, "Plan: 1 to import, 0 to add, 0 to change, 0 to destroy.") {
		t.Fatalf("not an import without a change:\n%s", out)
	}
	if shown, want := importedFrom(out), map[string]string{"contabo_instance.web": strconv.FormatInt(id, 10)}; !maps.Equal(shown, want) {
		t.Errorf("the commands of the guide show the imports %v, want %v\n%s", shown, want, out)
	}
	w.follow("## 7. Apply it")

	for _, argument := range []string{`license = "PleskHost"`, `period = 12`, `backup_add_on = true`} {
		t.Run(argument, func(t *testing.T) {
			t.Cleanup(func() { fake.ChangeInstance(id, func(i *contabo.InstanceResponse) { i.DisplayName = "web" }) })
			recorded, calls := w.in(t), fake.Calls()
			write(recorded, "web", argument)
			plan := recorded.plan()
			if len(plan.dangers) > 0 || len(plan.changes) != 1 || !strings.Contains(plan.text, "taken over unchecked") {
				t.Errorf("before any change: plans %v, changes %v, want a change with a warning\n%s", plan.dangers, plan.changes, plan.text)
			}
			recorded.run("apply", planFile)
			onlyRead(t, calls, fake.Calls())

			changed := w.in(t)
			write(changed, "renamed", "")
			changed.run("apply", "-auto-approve")
			write(changed, "renamed", argument)
			plan = changed.plan()
			if strings.Contains(plan.text, "taken over unchecked") {
				t.Errorf("after a change, the server is still taken over unchecked:\n%s", plan.text)
			}
			if argument != `backup_add_on = true` {
				if len(plan.dangers) != 1 {
					t.Errorf("after a change: plans %v, want a replacement\n%s", plan.dangers, plan.text)
				}
				return
			}
			orders := fake.Calls()["upgradeInstance"]
			changed.run("apply", planFile)
			if n := fake.Calls()["upgradeInstance"] - orders; n != 1 {
				t.Errorf("after a change, the backup add-on was ordered %d times, want once", n)
			}
		})
	}
}

// TestMigrationOrdersTheAddOnOnce imports a server for which Contabo's provider
// has ordered the private networking add-on.
func TestMigrationOrdersTheAddOnOnce(t *testing.T) {
	fake := fakeapi.New(t)
	id := fake.AddInstance("web")
	const addOn = "private_networking_add_on = true"
	write := func(w workspace, name, more string) {
		w.write("main.tf", readExample(t, "provider/after.tf")+fmt.Sprintf(`
resource "contabo_instance" "web" {
  display_name = %q
  %s
}

import {
  to = contabo_instance.web
  id = "%d"
}
`, name, more, id))
	}
	apply := func(w workspace, name, more string) int {
		t.Helper()
		before := fake.Calls()["upgradeInstance"]
		write(w, name, more)
		w.run("apply", "-auto-approve")
		return fake.Calls()["upgradeInstance"] - before
	}
	start := newWorkspace(t, fake)
	write(start, "web", "")
	start.run("init")

	inTime := start.in(t)
	if n := apply(inTime, "web", addOn) + apply(inTime, "renamed", addOn); n != 0 {
		t.Errorf("written down before the import, the add-on was ordered %d times, want never", n)
	}

	late := start.in(t)
	if n := apply(late, "web", "") + apply(late, "renamed again", ""); n != 0 {
		t.Errorf("without the argument, the add-on was ordered %d times", n)
	}
	saved := late.in(t)
	if n := apply(late, "renamed again", addOn); n != 1 {
		t.Errorf("written down after a change, the add-on was ordered %d times; the guide warns of one more order", n)
	}

	saved.run("state", "rm", "contabo_instance.web")
	if n := apply(saved, "renamed again", addOn) + apply(saved, "web", addOn); n != 0 {
		t.Errorf("after importing the server again, the add-on was ordered %d times, want never", n)
	}
}

// TestMigrationFirewallRules imports a firewall whose ports are written in another
// order, and then one with a rule that Contabo's provider never sent.
func TestMigrationFirewallRules(t *testing.T) {
	fake := fakeapi.New(t)
	any4 := []string{"0.0.0.0/0"}
	id := fake.AddFirewall("web", contabo.FirewallRuleRequest{
		Protocol: "tcp", DestPorts: []string{"22", "443", "8080"}, SrcCidr: contabo.SrcCidr{Ipv4: &any4}, Action: "accept", Status: "active",
	})
	w := newWorkspace(t, fake)
	write := func(more string) {
		w.write("main.tf", readExample(t, "provider/after.tf")+fmt.Sprintf(`
resource "contabo_firewall" "web" {
  name = "web"
  rules = {
    inbound = [
      { protocol = "tcp", dest_ports = ["8080", "22", "443"], src_cidr = { ipv4 = ["0.0.0.0/0"] } },
      %s
    ]
  }
}

import {
  to = contabo_firewall.web
  id = %q
}
`, more, id))
	}
	write("")
	w.run("init")
	plan := w.plan()
	if !regexp.MustCompile(`(?s)- "8080".*\+ "8080"|\+ "8080".*- "8080"`).MatchString(plan.text) {
		t.Errorf("another order of the ports does not show as the guide says:\n%s", plan.text)
	}
	if !reflect.DeepEqual(plan.firewallRules[0], plan.firewallRules[1]) {
		t.Errorf("another order changes what the firewall lets through: %v", plan.firewallRules)
	}

	write(`{ protocol = "tcp", dest_ports = ["25"], src_cidr = { ipv4 = ["0.0.0.0/0"] } },`)
	plan = w.plan()
	if !regexp.MustCompile(`(?s)\+ \{\s+\+ action .*\+ "25"`).MatchString(plan.text) {
		t.Errorf("the plan does not show the rule without action and status as added:\n%s", plan.text)
	}
	w.run("apply", planFile)
	if rules := fake.FirewallRules(id); len(rules) != 2 || rules[1].Action != "accept" || rules[1].Status != "active" {
		t.Errorf("the rule without action and status is not in effect: %v", rules)
	}
}

// TestMigrationRefusesOldArguments holds the tables of the guide against the
// provider: what they call refused or gone has to be an error.
func TestMigrationRefusesOldArguments(t *testing.T) {
	const (
		server   = "resource \"contabo_instance\" \"x\" {\n  %s\n}\n"
		firewall = "resource \"contabo_firewall\" \"x\" {\n  name  = \"x\"\n  rules = { inbound = [%s] }\n}\n"
		network  = "resource \"contabo_private_network\" \"x\" {\n  %s\n}\n"
		image    = "resource \"contabo_image\" \"x\" {\n  name    = \"x\"\n  url     = %q\n  os_type = \"Linux\"\n  version = \"1\"\n}\n"
		storage  = "resource \"contabo_object_storage\" \"x\" {\n  region                   = %q\n  total_purchased_space_tb = 0.5\n  %s\n}\n"
		snapshot = "resource \"contabo_snapshot\" \"x\" {\n  %s\n}\n"
		secret   = "resource \"contabo_secret\" \"x\" {\n  name  = \"x\"\n  type  = \"password\"\n  value = \"Str0ng!Passw0rd\"\n}\n"
		tag      = "resource \"contabo_tag\" \"x\" {\n  name  = \"x\"\n  color = %q\n}\n"
		assigned = "resource \"contabo_tag_assignment\" \"x\" {\n  tag_id        = 1\n  resource_type = \"instance\"\n  resource_id   = \"1\"\n}\n"
	)
	show := func(expression string) string { return "output \"x\" {\n  value = " + expression + "\n}\n" }
	goodImage, goodStorage := fmt.Sprintf(image, "https://example.com/x.iso"), fmt.Sprintf(storage, "EU", "")
	w := newWorkspace(t, fakeapi.New(t))
	head := readExample(t, "provider/after.tf")
	w.write("main.tf", head)
	w.run("init")
	for _, c := range []struct{ what, config, seen string }{
		{"numbers as keys of for_each", fmt.Sprintf(server, "") + "resource \"contabo_tag\" \"y\" {\n  for_each = toset([contabo_instance.x.id])\n  name     = each.key\n  color    = \"#0A78C3\"\n}\n", `Invalid for_each`},
		{"period", fmt.Sprintf(server, "period = 3"), `period value must be one of`},
		{"license", fmt.Sprintf(server, `license = "Plesk"`), `license value must be one of`},
		{"cancel_date", fmt.Sprintf(server, `cancel_date = "2027-01-01"`), `cancel_date`},
		{"add_ons", fmt.Sprintf(server, "add_ons = []"), `add_ons`},
		{"existing_instance_id", fmt.Sprintf(server, `existing_instance_id = "1"`), `existing_instance_id`},
		{"last_updated of a server", fmt.Sprintf(server, "") + show("contabo_instance.x.last_updated"), `Unsupported attribute`},
		{"one of the ssh_keys", fmt.Sprintf(server, "") + show("contabo_instance.x.ssh_keys[0]"), `Invalid index`},
		{"user_data in an output", fmt.Sprintf(server, `user_data = "x"`) + show("contabo_instance.x.user_data"), `sensitive`},
		{"value in an output", secret + show("contabo_secret.x.value"), `sensitive`},
		{"a rule that drops", fmt.Sprintf(firewall, `{ protocol = "", action = "drop" }`), `action value must be one of`},
		{"no protocol", fmt.Sprintf(firewall, `{ dest_ports = ["22"] }`), `"protocol" is required`},
		{"any protocol", fmt.Sprintf(firewall, `{ protocol = "any" }`), `protocol value must be one of`},
		{"instances_status", fmt.Sprintf(firewall, "") + show("contabo_firewall.x.instances_status"), `Unsupported attribute`},
		{"another file", fmt.Sprintf(image, "https://example.com/latest"), `url must be an http or https link`},
		{"last_updated of an image", goodImage + show("contabo_image.x.last_updated"), `Unsupported attribute`},
		{"auto_scaling without a limit", fmt.Sprintf(storage, "EU", `auto_scaling = { state = "disabled" }`), `"size_limit_tb"\s+is required`},
		{"error_message in auto_scaling", goodStorage + show("contabo_object_storage.x.auto_scaling.error_message"), `Unsupported attribute`},
		{"a region in words", fmt.Sprintf(storage, "European Union", ""), `region value must be one of`},
		{"no name of a network", fmt.Sprintf(network, ""), `"name" is required`},
		{"a name of a network", fmt.Sprintf(network, `name = "my net"`), `name may only contain`},
		{"instances of a network", fmt.Sprintf(network, `name = "x"`) + show("contabo_private_network.x.instances"), `Unsupported attribute`},
		{"updated_at of a network", fmt.Sprintf(network, `name = "x"`) + show("contabo_private_network.x.updated_at"), `Unsupported attribute`},
		{"no server of a snapshot", fmt.Sprintf(snapshot, `name = "x"`), `"instance_id" is required`},
		{"no name of a snapshot", fmt.Sprintf(snapshot, "instance_id = 1"), `"name" is required`},
		{"a name of a snapshot", fmt.Sprintf(snapshot, "instance_id = 1\n  name = \"before_upgrade\""), `name may contain only`},
		{"an empty description", fmt.Sprintf(snapshot, "instance_id = 1\n  name = \"x\"\n  description = \"\""), `description string length`},
		{"a short colour", fmt.Sprintf(tag, "#fff"), `color must be a #`},
		{"id of a tag assignment", assigned + show("contabo_tag_assignment.x.id"), `Unsupported attribute`},
	} {
		w.write("main.tf", head+c.config)
		out, code := w.try("validate")
		if code == 0 { // OpenTofu 1.11 finds some of them only here
			out, code = w.try("plan")
		}
		if code == 0 || !regexp.MustCompile(c.seen).MatchString(strings.Join(strings.Fields(out), " ")) {
			t.Errorf("%s: exit code %d, want an error with %q\n%s", c.what, code, c.seen, out)
		}
	}
	w.write("main.tf", head+goodImage+goodStorage+secret+assigned+fmt.Sprintf(server, `user_data = "x"`)+
		fmt.Sprintf(firewall, "")+fmt.Sprintf(network, `name = "x"`)+fmt.Sprintf(snapshot, "instance_id = 1\n  name = \"before-upgrade\"")+fmt.Sprintf(tag, "#ffffff"))
	w.run("validate") // so that none of the errors above has another cause
}

// TestMigrationDataSources reads everything that the guide says is called
// otherwise in a data source.
func TestMigrationDataSources(t *testing.T) {
	fake := fakeapi.New(t)
	w := newWorkspace(t, fake)
	w.write("main.tf", importBlocks.ReplaceAllString(migrationExamples(t, "after"), "")+`
locals {
  seen = {
    server          = data.contabo_instance.web.ip_config.v4.ip == contabo_instance.web.ip_config.v4.ip
    further_address = data.contabo_instance.web.additional_ips[0].v4.ip == "192.0.2.99"
    image           = data.contabo_image.alpine.last_modified_date != ""
    firewall        = data.contabo_firewall.web.instances[*].instance_id == tolist([contabo_instance.web.id])
    firewall_status = data.contabo_firewall.web.instance_status[0].status != ""
    firewalls       = data.contabo_firewalls.web.firewalls[0].id == contabo_firewall.web.id
    network         = data.contabo_private_network.backend.instances[*].instance_id == tolist([contabo_instance.web.id])
    network_address = data.contabo_private_network.backend.instances[0].private_ip_config.v4[0].ip == contabo_private_network_assignment.web.private_ips[0]
    storage         = data.contabo_object_storage.backup.region_name != "" && data.contabo_object_storage.backup.auto_scaling.state == "enabled"
    storages        = data.contabo_object_storages.backup.object_storages[0].id == contabo_object_storage.backup.id
    snapshot        = data.contabo_snapshot.before_upgrade.name == "before-upgrade"
    secret          = nonsensitive(data.contabo_secret.root.value != "")
    tag             = data.contabo_tag.production.name == "production"
    tag_assignment  = data.contabo_tag_assignment.web.tag_name == "production"
  }
}

output "missed" {
  value = [for name, seen in local.seen : name if !seen]
}

data "contabo_instance" "web" {
  id = contabo_instance.web.id
}

data "contabo_image" "alpine" {
  id = contabo_image.alpine.id
}

data "contabo_firewall" "web" {
  id         = contabo_firewall.web.id
  depends_on = [contabo_firewall_assignment.web]
}

data "contabo_firewalls" "web" {
  name       = "web"
  depends_on = [contabo_firewall.web]
}

data "contabo_private_network" "backend" {
  id         = contabo_private_network.backend.id
  depends_on = [contabo_private_network_assignment.web]
}

data "contabo_object_storage" "backup" {
  id = contabo_object_storage.backup.id
}

data "contabo_object_storages" "backup" {
  display_name = "backup"
  depends_on   = [contabo_object_storage.backup]
}

data "contabo_snapshot" "before_upgrade" {
  instance_id = contabo_instance.web.id
  id          = contabo_snapshot.before_upgrade.id
}

data "contabo_secret" "root" {
  id = contabo_secret.root.id
}

data "contabo_tag" "production" {
  id = contabo_tag.production.id
}

data "contabo_tag_assignment" "web" {
  tag_id        = contabo_tag_assignment.web.tag_id
  resource_type = contabo_tag_assignment.web.resource_type
  resource_id   = contabo_tag_assignment.web.resource_id
}
`)
	w.run("init")
	w.run("apply", "-auto-approve", "-target=contabo_instance.web")
	server, err := strconv.ParseInt(w.ids()["contabo_instance.web"], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	fake.ChangeInstance(server, func(i *contabo.InstanceResponse) {
		i.AdditionalIps = []contabo.AdditionalIp{{V4: contabo.IpV43{Ip: "192.0.2.99", NetmaskCidr: 24, Gateway: "192.0.2.1"}}}
	})
	w.run("apply", "-auto-approve")
	if missed := strings.TrimSpace(w.run("output", "-json", "missed")); missed != "[]" {
		t.Errorf("not what the guide says of the data sources: %s", missed)
	}
}

// TestMigrationCancelsAfterwards imports a server and an object storage and then
// destroys them, which Contabo's provider cannot do.
func TestMigrationCancelsAfterwards(t *testing.T) {
	fake := fakeapi.New(t)
	w := newWorkspace(t, fake)
	server := fake.AddInstance("web")
	provider, kept := readExample(t, "provider/after.tf"), fmt.Sprintf(`
resource "contabo_instance" "web" {
  display_name = "web"

  lifecycle {
    prevent_destroy = true
  }
}

import {
  to = contabo_instance.web
  id = "%d"
}
`, server)
	storage := importBlocks.ReplaceAllString(readExample(t, "object_storage/after.tf"), "")
	w.write("main.tf", provider+kept+storage)
	w.run("init")
	w.run("apply", "-auto-approve")

	calls := fake.Calls()
	if out, code := w.try("destroy", "-auto-approve"); code == 0 || !strings.Contains(out, "prevent_destroy") {
		t.Errorf("prevent_destroy does not stop a destroy; exit code %d\n%s", code, out)
	}
	onlyRead(t, calls, fake.Calls())

	w.write("main.tf", provider)
	w.run("apply", "-auto-approve")
	if now := fake.Calls(); now["cancelInstance"] != 1 || now["CancelObjectStorage"] != 1 {
		t.Errorf("without their blocks, the server was cancelled %d times and the object storage %d times, want once each",
			now["cancelInstance"], now["CancelObjectStorage"])
	}
}

// TestMigrationWithoutASnapshot imports a snapshot that Contabo has deleted.
func TestMigrationWithoutASnapshot(t *testing.T) {
	fake := fakeapi.New(t)
	server := fake.AddInstance("web")
	id := fake.AddSnapshot(server, "before-upgrade")
	fake.RemoveSnapshot(server, id)
	w := newWorkspace(t, fake)
	w.write("main.tf", readExample(t, "provider/after.tf")+fmt.Sprintf(`
resource "contabo_snapshot" "before_upgrade" {
  instance_id = %d
  name        = "before-upgrade"
}

import {
  to = contabo_snapshot.before_upgrade
  id = "%d/%s"
}
`, server, server, id))
	w.run("init")
	if out, code := w.try("plan"); code == 0 || !strings.Contains(out, "non-existent") {
		t.Errorf("the plan has to fail over a snapshot that is gone; exit code %d\n%s", code, out)
	}
}

var importLine = regexp.MustCompile(`(?m)^(contabo_\S+) (\S+)$`)

// importedFrom reads the addresses and ids off the list that the guide's step 6
// prints after the plan.
func importedFrom(out string) map[string]string {
	_, list, _ := strings.Cut(out, "tofu apply \""+planFile+"\"")
	found := map[string]string{}
	for _, line := range importLine.FindAllStringSubmatch(list, -1) {
		found[line[1]] = line[2]
	}
	return found
}

// spelledAlike makes two sets of firewall rules equal when they let the same
// traffic through: a single address equals its range of one, the order in a list
// does not count, and an empty value equals a missing one, "any" included.
func spelledAlike(t *testing.T, rules any) any {
	t.Helper()
	text, err := json.Marshal(rules)
	if err != nil {
		t.Fatal(err)
	}
	var parsed any
	if err := json.Unmarshal(text, &parsed); err != nil {
		t.Fatal(err)
	}
	var alike func(any) any
	alike = func(v any) any {
		switch v := v.(type) {
		case string:
			if address, err := netip.ParseAddr(v); err == nil {
				return netip.PrefixFrom(address, address.BitLen()).String()
			}
			if v == "any" {
				return ""
			}
		case []any:
			for i := range v {
				v[i] = alike(v[i])
			}
			slices.SortFunc(v, func(a, b any) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
		case map[string]any:
			for name := range v {
				v[name] = alike(v[name])
				if value := reflect.ValueOf(v[name]); !value.IsValid() || value.IsZero() || (value.Kind() != reflect.String && value.Len() == 0) {
					delete(v, name)
				}
			}
		}
		return v
	}
	return alike(parsed)
}

// withPassword lists the files that hold the root password in plain text. A plan
// is an archive, so it is looked into through tofu.
func (w workspace) withPassword() []string {
	w.t.Helper()
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		w.t.Fatal(err)
	}
	var found []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		text := ""
		if entry.Name() == planFile {
			text = w.run("show", "-json", planFile)
		} else {
			text = w.read(entry.Name())
		}
		if strings.Contains(text, rootPassword) {
			found = append(found, entry.Name())
		}
	}
	return found
}

// TestMigrationDoesNotApplyARejectedPlan saves a plan that erases a server's
// disk, corrects the configuration and goes on with the commands of the guide.
func TestMigrationDoesNotApplyARejectedPlan(t *testing.T) {
	fake := fakeapi.New(t)
	id := fake.AddInstance("web")
	w := newWorkspace(t, fake)
	config := func(image string) string {
		return readExample(t, "provider/after.tf") + fmt.Sprintf(`
resource "contabo_instance" "web" {
  display_name = "web"
  product_id   = "V153"
  region       = "EU"
  image_id     = %q
  user_data    = "#cloud-config"

  lifecycle {
    prevent_destroy = true
  }
}

import {
  to = contabo_instance.web
  id = "%d"
}
`, image, id)
	}
	before := fake.Instance(id)
	w.write("main.tf", config("another"))
	w.run("init")
	if out := w.follow("## 6. Check the plan"); !strings.Contains(out, "will be installed again and lose its data") {
		t.Fatalf("the plan with the wrong image does not warn:\n%s", out)
	}

	w.write("main.tf", config(*before.ImageId))
	w.follow("### If the plan shows something else")
	w.follow("## 7. Apply it")
	if n := fake.Calls()["reinstallInstance"]; n != 0 {
		t.Errorf("the rejected plan was applied: the server was installed again %d times, its image is %q, was %q",
			n, *fake.Instance(id).ImageId, *before.ImageId)
	}
}

// guideCommands returns the shell blocks of one section of the guide, without
// those of the sections below it.
func guideCommands(t *testing.T, heading string) []string {
	t.Helper()
	guide, err := os.ReadFile("../../templates/guides/migration.md.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(guide), "\n"+heading+"\n")
	section, _, _ = strings.Cut(section, "\n##")
	var commands []string
	for _, block := range shellBlocks.FindAllStringSubmatch(section, -1) {
		commands = append(commands, block[1])
	}
	return commands
}

var shellBlocks = regexp.MustCompile("(?s)\n```shell\n(.*?)```")

// follow types the commands of one section of the guide as they stand there.
func (w workspace) follow(heading string) string {
	w.t.Helper()
	commands := guideCommands(w.t, heading)
	if len(commands) == 0 {
		w.t.Fatalf("the guide shows no commands under %q", heading)
	}
	cmd := exec.Command("sh", "-ec", strings.Join(commands, "\n"))
	cmd.Dir, cmd.Env = w.dir, w.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.t.Fatalf("%s: %v\n%s", heading, err, out)
	}
	return string(out)
}

// onlyRead fails when anything but reads was called between two looks.
func onlyRead(t *testing.T, before, after map[string]int) {
	t.Helper()
	for _, operation := range slices.Sorted(maps.Keys(after)) {
		read := strings.HasPrefix(operation, "retrieve") || strings.HasPrefix(operation, "list")
		if n := after[operation] - before[operation]; n > 0 && !read {
			t.Errorf("%s was called %d times", operation, n)
		}
	}
}

// withRealIDs puts the ids of the objects in the place of those in the examples.
func withRealIDs(t *testing.T, config string, ids map[string]string) string {
	t.Helper()
	return importTarget.ReplaceAllStringFunc(config, func(block string) string {
		parts := importTarget.FindStringSubmatch(block)
		id, ok := ids[parts[2]]
		if !ok {
			t.Fatalf("%s is imported but was never made", parts[2])
		}
		return parts[1] + parts[2] + parts[3] + strconv.Quote(id)
	})
}

func readExample(t *testing.T, name string) string {
	t.Helper()
	text, err := os.ReadFile("../../examples/migration/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// migrationExamples joins the files the guide shows for one side. The bucket is
// not among them: only the other provider has it.
func migrationExamples(t *testing.T, side string) string {
	t.Helper()
	var all strings.Builder
	for _, name := range []string{"provider", "secret", "image", "instance", "private_network", "firewall", "object_storage", "snapshot", "tag"} {
		all.WriteString(readExample(t, name+"/"+side+".tf"))
		all.WriteString("\n")
	}
	return all.String()
}

// workspace is a directory in which tofu runs as it does for a user.
type workspace struct {
	t    *testing.T
	dir  string
	home string
	env  []string
}

// settingsForMirror returns a configuration file for tofu that takes this provider
// from a directory and every other one from its registry.
func settingsForMirror(t *testing.T, mirror string) string {
	t.Helper()
	settings := filepath.Join(t.TempDir(), "tofurc")
	if err := os.WriteFile(settings, fmt.Appendf(nil, `
provider_installation {
  filesystem_mirror {
    path    = %q
    include = ["registry.opentofu.org/ezintz/contabo"]
  }
  direct {
    exclude = ["registry.opentofu.org/ezintz/contabo"]
  }
}`, mirror), 0o600); err != nil {
		t.Fatal(err)
	}
	return settings
}

// newWorkspace lets tofu find this build under the address of the released
// provider, so that `tofu init` installs it as it would a release.
func newWorkspace(t *testing.T, fake *fakeapi.Server) workspace {
	t.Helper()
	const version = "0.999.0" // above every release the examples allow
	mirror := t.TempDir()
	binary := filepath.Join(mirror, "registry.opentofu.org/ezintz/contabo", version, runtime.GOOS+"_"+runtime.GOARCH, "terraform-provider-contabo_v"+version)
	if out, err := exec.Command("go", "build", "-o", binary, "../..").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	w := workspace{t: t, dir: t.TempDir(), home: t.TempDir()}
	w.write("variables.tf", `
variable "contabo_client_id" {}
variable "contabo_client_secret" {}
variable "contabo_user" {}
variable "contabo_password" {}
variable "root_password" {}
`)
	w.env = append(os.Environ(),
		"TF_CLI_ARGS=-no-color",
		// Contabo's provider keeps its login in the home directory and would
		// use one it finds there.
		"HOME="+w.home,
		"TF_CLI_CONFIG_FILE="+settingsForMirror(t, mirror),
		"CNTB_API="+fake.URL, "CNTB_OAUTH2_TOKEN_URL="+fake.TokenURL,
		"CONTABO_API_URL="+fake.URL, "CONTABO_TOKEN_URL="+fake.TokenURL,
		"TF_VAR_contabo_client_id="+fakeapi.ClientID, "TF_VAR_contabo_client_secret="+fakeapi.ClientSecret,
		"TF_VAR_contabo_user="+fakeapi.APIUser, "TF_VAR_contabo_password="+fakeapi.APIPassword,
		"TF_VAR_root_password="+rootPassword,
	)
	return w
}

// in copies the workspace for a subtest, which may then do as it likes.
func (w workspace) in(t *testing.T) workspace {
	t.Helper()
	copied := workspace{t: t, dir: filepath.Join(t.TempDir(), "copy"), home: w.home, env: w.env}
	if err := os.CopyFS(copied.dir, os.DirFS(w.dir)); err != nil {
		t.Fatal(err)
	}
	return copied
}

func (w workspace) write(name, content string) {
	w.t.Helper()
	if err := os.WriteFile(filepath.Join(w.dir, name), []byte(content), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

func (w workspace) read(name string) string {
	w.t.Helper()
	text, err := os.ReadFile(filepath.Join(w.dir, name))
	if err != nil {
		w.t.Fatal(err)
	}
	return string(text)
}

// try runs tofu and returns what it wrote and its exit code.
func (w workspace) try(arguments ...string) (string, int) {
	w.t.Helper()
	cmd := exec.Command("tofu", arguments...)
	cmd.Dir, cmd.Env = w.dir, w.env
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil {
		w.t.Fatal(err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

func (w workspace) run(arguments ...string) string {
	w.t.Helper()
	out, code := w.try(arguments...)
	if code != 0 {
		w.t.Fatalf("tofu %s: exit code %d\n%s", strings.Join(arguments, " "), code, out)
	}
	return out
}

var (
	shownArgument = regexp.MustCompile(`(?m)^    (\w+) += "?([^"\n\[{]+)"?$`)
	shownServers  = regexp.MustCompile(`(?m)^    instance_ids += \[((?:\s+\d+,)*)\s+\]$`)
)

// ids finds the ids by which the objects are imported in the way of the guide's
// step 3: from what `tofu state show` prints, put together as its table says. The
// addresses are those after the migration.
func (w workspace) ids() map[string]string {
	w.t.Helper()
	ids := map[string]string{}
	for _, address := range strings.Fields(w.run("state", "list")) {
		if strings.HasPrefix(address, "data.") {
			continue
		}
		out := w.run("state", "show", address)
		shown := map[string]string{}
		for _, argument := range shownArgument.FindAllStringSubmatch(out, -1) {
			shown[argument[1]] = argument[2]
		}
		kind, name, _ := strings.Cut(address, ".")
		id := shown["id"]
		switch kind {
		case "contabo_instance_snapshot", "contabo_snapshot":
			kind, id = "contabo_snapshot", shown["instance_id"]+"/"+id
		case "contabo_tag_assignment":
			id = shown["tag_id"] + "/" + shown["resource_type"] + "/" + shown["resource_id"]
		case "contabo_firewall_assignment":
			id = shown["firewall_id"] + "/" + shown["instance_id"]
		case "contabo_private_network_assignment":
			id = shown["private_network_id"] + "/" + shown["instance_id"]
		}
		if id == "" || strings.HasPrefix(id, "/") || strings.HasSuffix(id, "/") {
			w.t.Errorf("tofu state show %s does not show the id to import by:\n%s", address, out)
		}
		ids[kind+"."+name] = id
		if servers := shownServers.FindStringSubmatch(out); servers != nil {
			for _, server := range strings.Fields(servers[1]) {
				ids[kind+"_assignment.web"] = id + "/" + strings.TrimSuffix(server, ",")
			}
		}
	}
	return ids
}

const (
	planFile     = "migration.tfplan"
	rootPassword = "Str0ng!Passw0rd"
)

type plannedChanges struct {
	text    string
	imports int
	changes map[string][]string // the arguments updated in place, by address
	dangers []string            // created, replaced or destroyed
	// firewallRules are the rules of the firewall before and after.
	firewallRules [2]any
}

// plan writes the plan file and says what is in it.
func (w workspace) plan() plannedChanges {
	w.t.Helper()
	return w.savedPlan(w.run("plan", "-out="+planFile))
}

// savedPlan says what is in the plan file. text is what was printed about it.
func (w workspace) savedPlan(text string) plannedChanges {
	w.t.Helper()
	p := plannedChanges{text: text, changes: map[string][]string{}}
	var plan tfjson.Plan
	cmd := exec.Command("tofu", "show", "-json", planFile)
	cmd.Dir, cmd.Env = w.dir, w.env
	out, err := cmd.Output()
	if err != nil {
		w.t.Fatal(err)
	}
	if err := json.Unmarshal(out, &plan); err != nil {
		w.t.Fatal(err)
	}
	configured := map[string]map[string]*tfjson.Expression{}
	for _, r := range plan.Config.RootModule.Resources {
		configured[r.Address] = r.Expressions
	}
	for _, change := range plan.ResourceChanges {
		if change.Change.Importing != nil {
			p.imports++
		}
		before, _ := change.Change.Before.(map[string]any)
		after, _ := change.Change.After.(map[string]any)
		if change.Address == "contabo_firewall.web" {
			p.firewallRules = [2]any{spelledAlike(w.t, before["rules"]), spelledAlike(w.t, after["rules"])}
		}
		switch actions := change.Change.Actions; {
		case actions.NoOp():
		case actions.Update():
			unknown, _ := change.Change.AfterUnknown.(map[string]any)
			// What Contabo fills in is unknown during any update. An argument
			// that is given must not be.
			p.changes[change.Address] = []string{}
			for _, name := range slices.Sorted(maps.Keys(before)) {
				_, given := configured[change.Address][name]
				if value, known := after[name]; (known && !reflect.DeepEqual(value, before[name])) || (given && unknown[name] == true) {
					p.changes[change.Address] = append(p.changes[change.Address], name)
				}
			}
		default:
			p.dangers = append(p.dangers, fmt.Sprintf("%s %v", change.Address, actions))
		}
	}
	return p
}
