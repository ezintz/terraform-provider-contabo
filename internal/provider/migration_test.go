package provider

import (
	"encoding/json"
	"flag"
	"fmt"
	"maps"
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

	"github.com/ezintz/terraform-provider-contabo/internal/fakeapi"
)

var migrateFrom = flag.String("migrate-from", "", "version of Contabo's own provider, such as 0.1.44, to begin the migration with; "+
	"it is downloaded from the OpenTofu registry")

// The two tests here carry out docs/guides/migration.md with the example files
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
	migrate(t, w, fake, after)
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
		if len(plan.dangers) > 0 || slices.Contains(plan.changes, left) || plan.imports != len(importTarget.FindAllString(config, -1)) {
			t.Errorf("creates, replaces or destroys %v, changes %v, imports %d\n%s", plan.dangers, plan.changes, plan.imports, plan.text)
		}
		onlyRead(t, calls, fake.Calls())
	})

	migrate(t, w, fake, after)
}

var (
	importBlocks = regexp.MustCompile(`(?s)\nimport \{.*?\n\}\n`)
	importTarget = regexp.MustCompile(`(to = )(\S+)(\n  id = )"[^"]*"`)
)

// migrate follows the guide from the point where the objects exist and are in
// the state, and checks at every step what the guide says will be seen.
func migrate(t *testing.T, w workspace, fake *fakeapi.Server, after string) {
	t.Helper()
	const backup = "before-migration.tfstate"
	old, ids := w.read("main.tf"), w.ids()
	w.write(backup, w.run("state", "pull"))
	managed := strings.Fields(w.run("state", "list"))
	for _, address := range managed {
		if out := w.run("state", "show", address); !strings.Contains(out, "id ") {
			t.Errorf("tofu state show %s shows no id:\n%s", address, out)
		}
	}
	number, err := strconv.ParseInt(ids["contabo_instance.web"], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	server, calls := fake.Instance(number), fake.Calls()

	after = withRealIDs(t, after, ids)
	imported := len(importTarget.FindAllString(after, -1))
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
		plan := w.plan()
		if len(plan.dangers) > 0 {
			t.Fatalf("the migration plans %v\n%s", plan.dangers, plan.text)
		}
		for _, address := range plan.changes {
			if !slices.Contains([]string{"contabo_firewall.web", "contabo_instance.web", "contabo_secret.laptop", "contabo_secret.root"}, address) {
				t.Errorf("the migration changes %s, which the guide does not mention\n%s", address, plan.text)
			}
		}
		summary := fmt.Sprintf("Plan: %d to import, 0 to add, %d to change, 0 to destroy.", imported, len(plan.changes))
		if plan.imports != imported || !strings.Contains(plan.text, summary) {
			t.Errorf("%d of %d objects are imported, want %q\n%s", plan.imports, imported, summary, plan.text)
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
	w.run("state", "push", "-force", backup)
	w.run("init")
	if again := strings.Fields(w.run("state", "list")); !slices.Equal(again, managed) {
		t.Fatalf("the backup brought back %v, want %v", again, managed)
	}
	if plan := w.plan(); len(plan.dangers) > 0 {
		t.Errorf("after going back, the old configuration plans %v\n%s", plan.dangers, plan.text)
	}
	w.run(append([]string{"state", "rm"}, managed...)...)

	check()
	onlyRead(t, calls, fake.Calls())
	w.run("apply", planFile)
	made := fake.Calls()
	delete(made, "updateSecret") // the values, sent once more
	delete(made, "putFirewall")  // the rules, spelled another way
	onlyRead(t, calls, made)
	if now := fake.Instance(number); !reflect.DeepEqual(now, server) {
		t.Errorf("the server changed:\nbefore %+v\nafter  %+v", server, now)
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
		t.Errorf("a plan after the migration is not empty; exit code %d\n%s", code, out)
	}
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
	const correction = "### If the plan shows something else"
	if len(guideCommands(t, correction)) > 0 {
		w.follow(correction)
	} else {
		w.run("plan") // the guide only says "plan again"
	}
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
	t   *testing.T
	dir string
	env []string
}

// newWorkspace lets tofu find this build under the address of the released
// provider, so that `tofu init` installs it as it would a release.
func newWorkspace(t *testing.T, fake *fakeapi.Server) workspace {
	t.Helper()
	const version = "999.0.0" // above every release
	mirror := t.TempDir()
	binary := filepath.Join(mirror, "registry.opentofu.org/ezintz/contabo", version, runtime.GOOS+"_"+runtime.GOARCH, "terraform-provider-contabo_v"+version)
	if out, err := exec.Command("go", "build", "-o", binary, "../..").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	w := workspace{t: t, dir: t.TempDir()}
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
		"HOME="+t.TempDir(),
		"TF_CLI_CONFIG_FILE="+settings,
		"CNTB_API="+fake.URL, "CNTB_OAUTH2_TOKEN_URL="+fake.TokenURL,
		"CONTABO_API_URL="+fake.URL, "CONTABO_TOKEN_URL="+fake.TokenURL,
		"TF_VAR_contabo_client_id="+fakeapi.ClientID, "TF_VAR_contabo_client_secret="+fakeapi.ClientSecret,
		"TF_VAR_contabo_user="+fakeapi.APIUser, "TF_VAR_contabo_password="+fakeapi.APIPassword,
		"TF_VAR_root_password=Str0ng!Passw0rd",
	)
	return w
}

// in copies the workspace for a subtest, which may then do as it likes.
func (w workspace) in(t *testing.T) workspace {
	t.Helper()
	copied := workspace{t: t, dir: filepath.Join(t.TempDir(), "copy"), env: w.env}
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

// ids returns the ids by which the objects in the state are imported, under the
// addresses they have after the migration.
func (w workspace) ids() map[string]string {
	w.t.Helper()
	var state struct {
		Resources []struct {
			Mode, Type, Name string
			Instances        []struct{ Attributes map[string]any }
		}
	}
	if err := json.Unmarshal([]byte(w.run("state", "pull")), &state); err != nil {
		w.t.Fatal(err)
	}
	ids := map[string]string{}
	for _, r := range state.Resources {
		if r.Mode == "data" {
			continue
		}
		id := r.Instances[0].Attributes["id"]
		if number, ok := id.(float64); ok {
			id = int64(number)
		}
		ids[strings.Replace(r.Type, "contabo_instance_snapshot", "contabo_snapshot", 1)+"."+r.Name] = fmt.Sprint(id)
	}
	server := ids["contabo_instance.web"]
	ids["contabo_snapshot.before_upgrade"] = server + "/" + ids["contabo_snapshot.before_upgrade"]
	ids["contabo_private_network_assignment.web"] = ids["contabo_private_network.backend"] + "/" + server
	ids["contabo_firewall_assignment.web"] = ids["contabo_firewall.web"] + "/" + server
	ids["contabo_tag_assignment.web"] = ids["contabo_tag.production"] + "/instance/" + server
	return ids
}

const planFile = "migration.tfplan"

type plannedChanges struct {
	text    string
	imports int
	changes []string // updated in place
	dangers []string // created, replaced or destroyed
}

// plan writes the plan file and says what is in it.
func (w workspace) plan() plannedChanges {
	w.t.Helper()
	p := plannedChanges{text: w.run("plan", "-out="+planFile)}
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
	for _, change := range plan.ResourceChanges {
		if change.Change.Importing != nil {
			p.imports++
		}
		switch actions := change.Change.Actions; {
		case actions.NoOp():
		case actions.Update():
			p.changes = append(p.changes, change.Address)
		default:
			p.dangers = append(p.dangers, fmt.Sprintf("%s %v", change.Address, actions))
		}
	}
	return p
}
