package provider

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

const (
	powerRunning = "running"
	powerStopped = "stopped"

	stopClean = "shutdown"
	stopHard  = "stop"

	// Installing takes minutes, but a server that has to be set up by hand or
	// waits for a payment takes longer.
	defaultInstanceTimeout = time.Hour

	// importedKey marks a server that was imported and not changed since. See
	// changed.
	importedKey = "imported"

	// looksForReinstall is how often a server is looked at for a sign that a new
	// installation has begun.
	looksForReinstall = 12
)

type instanceResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure   = (*instanceResource)(nil)
	_ resource.ResourceWithImportState = (*instanceResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*instanceResource)(nil)
)

func newInstanceResource() resource.Resource { return &instanceResource{} }

type instanceResourceModel struct {
	instanceFields
	RootPassword           types.Int64    `tfsdk:"root_password"`
	UserData               types.String   `tfsdk:"user_data"`
	License                types.String   `tfsdk:"license"`
	Period                 types.Int64    `tfsdk:"period"`
	PowerState             types.String   `tfsdk:"power_state"`
	StopMethod             types.String   `tfsdk:"stop_method"`
	PrivateNetworkingAddOn types.Bool     `tfsdk:"private_networking_add_on"`
	BackupAddOn            types.Bool     `tfsdk:"backup_add_on"`
	AdditionalIPsAddOn     types.Bool     `tfsdk:"additional_ips_add_on"`
	CustomImageAddOn       types.Bool     `tfsdk:"custom_image_add_on"`
	ExtraStorageAddOn      types.Object   `tfsdk:"extra_storage_add_on"`
	OtherAddOns            types.Set      `tfsdk:"other_add_ons"`
	Timeouts               timeouts.Value `tfsdk:"timeouts"`
}

type extraStorageModel struct {
	SSD  *[]string `tfsdk:"ssd"`
	NVMe *[]string `tfsdk:"nvme"`
}

type addOnModel struct {
	ID       int64 `tfsdk:"id"`
	Quantity int64 `tfsdk:"quantity"`
}

func (r *instanceResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_instance"
}

const (
	docErases = " **Changing it installs the server again and erases its disk**; the server keeps its id and addresses."
	docReplac = " Contabo cannot change it afterwards: changing it cancels the server and orders a new one."
	docUnread = " Contabo does not report it, so a difference made elsewhere goes unnoticed. Taking it out of the configuration changes nothing."
	docLogin  = " OpenTofu keeps what the server was last installed with and does not notice a change made elsewhere, " +
		"for example by `contabo_instance_password_reset`, because undoing it would erase the disk."
)

func (r *instanceResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	fixedText := func(doc string) schema.Attribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: doc, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
	}
	text := func(doc string) schema.Attribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: doc}
	}
	number := func(doc string) schema.Attribute {
		return schema.Int64Attribute{Computed: true, MarkdownDescription: doc}
	}
	address := func(doc string) schema.Attribute {
		return schema.SingleNestedAttribute{Computed: true, MarkdownDescription: doc, Attributes: map[string]schema.Attribute{
			"ip":           text("The address."),
			"netmask_cidr": number("Length of the network part in bits, for example `24`."),
			"gateway":      text("Address of the gateway."),
		}}
	}
	// chosen is text that Contabo fills in when it is left out.
	chosen := func(doc string, checks ...validator.String) schema.Attribute {
		return schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: doc, Validators: checks,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
	}
	addOn := func(doc string) schema.Attribute {
		return schema.BoolAttribute{Optional: true, MarkdownDescription: doc}
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "A server: a VPS or a VDS.\n\n" +
			"**Creating it places an order that Contabo bills.** Contabo cannot delete a server: **destroying it cancels it**, " +
			"after which it keeps running, and costing, until the end of its term. OpenTofu forgets the server at that moment. " +
			"Changing `product_id`, `license`, `period` or an add-on that can only be ordered with the server also cancels the server and " +
			"orders another. `prevent_destroy` in a `lifecycle` block guards against all of this.\n\n" +
			"Changing `image_id`, `ssh_keys`, `root_password`, `user_data`, `default_user` or `application_id` installs the same server " +
			"again, which **erases its disk**. The plan warns about it.\n\n" +
			"If the answer to such a call is lost, OpenTofu looks for signs that Contabo carried it out: a status of `installing` during the call or right afterwards, " +
			"the new image, or an entry in Contabo's audit log. If it finds one, it records the new values and installs nothing more. It sends the call " +
			"again only if the image was to change and the server still reports the old one 15 minutes later. If it cannot tell, it installs nothing, " +
			"and the plan fails with an error that says how to go on: import the server again if it was installed, or set the environment variable " +
			"`CONTABO_INSTALL_AGAIN` to the request id named there if it was not. A change to yet other values is carried out in any case.\n\n" +
			"OpenTofu waits until the server is installed and running. If that takes longer than the time limit or fails, the server is " +
			"ordered all the same, and OpenTofu marks it to be replaced at the next apply; run `tofu untaint` on it to keep it.\n\n" +
			"If the answer to the order is lost, OpenTofu looks for the server in Contabo's audit log. If it is not there, OpenTofu orders no other: " +
			"the plan fails with an error that says how to go on, which is to import the server if it was ordered, or to set the environment variable " +
			"`CONTABO_ORDER_AGAIN` to the request id named there if it was not. The same goes for add-ons ordered later, where the apply fails.\n\n" +
			"After `tofu import`, what Contabo does not report (`root_password`, `user_data`, `license`, `period` and the add-ons) is taken " +
			"from the configuration at the first apply as already true: nothing is installed or ordered for it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{Computed: true, MarkdownDescription: "Number Contabo gave the server.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}},
			"display_name": chosen("Name for the server, up to 255 characters. An empty text clears it.", stringvalidator.LengthAtMost(255)),
			"product_id": chosen("Product to order, for example `V153` (Cloud VPS 4). Contabo's own choice is `V153`."+docReplac+
				" After an upgrade in the customer panel, put the new product here.", stringvalidator.LengthAtLeast(1)),
			"region": chosen("Region to order the server in: `EU`, `US-central`, `US-east`, `US-west`, `SIN`, `UK`, `AUS`, `JPN` or `IND`. "+
				"Contabo's own choice is `EU`. It cannot be changed here, and a different value is refused: a move is requested with "+
				"`contabo_instance_region_change`.",
				stringvalidator.OneOf("EU", "US-central", "US-east", "US-west", "SIN", "UK", "AUS", "JPN", "IND")),
			"image_id": chosen("Id of the image to install. Contabo's own choice is Ubuntu 22.04."+docErases, stringvalidator.LengthAtLeast(1)),
			"application_id": chosen("Id of an application to install along with the image. An empty text means none." +
				docErases + docLogin),
			"default_user": chosen("User made for the login, with administrative rights: `admin` or `root` on Linux and BSD, `admin` or "+
				"`administrator` on Windows. Contabo's own choice is `admin`."+docErases+docLogin,
				stringvalidator.OneOf("root", "admin", "administrator")),
			"ssh_keys": schema.SetAttribute{
				Optional: true, Computed: true, ElementType: types.Int64Type,
				MarkdownDescription: "Ids of the secrets (`contabo_secret`) with the public SSH keys that may log in as the default user (Linux and BSD only)." +
					docErases + docLogin,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"root_password": schema.Int64Attribute{Optional: true,
				MarkdownDescription: "Id of the secret (`contabo_secret`) with the password of the default user." + docErases + docUnread},
			"user_data": schema.StringAttribute{Optional: true, Sensitive: true,
				MarkdownDescription: "[Cloud-init](https://cloud-init.io/) configuration the server is set up with at its first start. " +
					"It is stored in the state file, so keep passwords out of it." + docErases + docUnread},
			"license": schema.StringAttribute{Optional: true,
				MarkdownDescription: "Paid software licence to order with the server: `PleskAdmin`, `PleskHost`, `PleskPro`, or `cPanel` followed " +
					"by the number of accounts (`cPanel5`, `cPanel30`, `cPanel50`, and in steps of 50 up to `cPanel1000`). Not needed for Windows." +
					docReplac + docUnread,
				Validators: []validator.String{stringvalidator.OneOf(licenses()...)}},
			"period": schema.Int64Attribute{Optional: true,
				MarkdownDescription: "First contract period in months: `1`, `12` or `24`. One month when left out." + docReplac + docUnread,
				Validators:          []validator.Int64{int64validator.OneOf(1, 12, 24)}},

			"power_state": chosen("`running` or `stopped`. Setting it starts or stops the server; a stopped server costs the same. "+
				"How it is stopped is set by `stop_method`. A server in the rescue system counts as running.",
				stringvalidator.OneOf(powerRunning, powerStopped)),
			"stop_method": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(stopClean),
				MarkdownDescription: "How the server is stopped when `power_state` becomes `stopped`. `shutdown`, the default, presses the power " +
					"button and leaves it to the operating system to shut down cleanly; if it does not react, the apply fails at its time limit. " +
					"`stop` cuts the power, which can lose data.",
				Validators: []validator.String{stringvalidator.OneOf(stopClean, stopHard)}},

			"private_networking_add_on": addOn("Whether to order the paid private networking add-on, which a server needs to join a private network. " +
				"It can be added to an existing server. It cannot be given back through the API, so changing `true` to `false` is refused." + docUnread),
			"backup_add_on": addOn("Whether to order the paid automated backup. It can be added to an existing server. It cannot be given " +
				"back through the API, so changing `true` to `false` is refused." + docUnread),
			"additional_ips_add_on": addOn("Whether to order the paid add-on for additional IP addresses with the server." + docReplac + docUnread),
			"custom_image_add_on":   addOn("Whether to order the paid add-on for custom images with the server." + docReplac + docUnread),
			"extra_storage_add_on": schema.SingleNestedAttribute{Optional: true,
				MarkdownDescription: "Paid extra storage to order with the server." + docReplac + docUnread,
				Attributes: map[string]schema.Attribute{
					"ssd":  schema.ListAttribute{Optional: true, ElementType: types.StringType, MarkdownDescription: "SSD storage, \"the size in TB and the quantity\"; Contabo does not document how the two are written."},
					"nvme": schema.ListAttribute{Optional: true, ElementType: types.StringType, MarkdownDescription: "NVMe storage, written like `ssd`."},
				}},
			"other_add_ons": schema.SetNestedAttribute{Optional: true,
				MarkdownDescription: "Other paid add-ons to order with the server, by number." + docReplac + docUnread,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": schema.Int64Attribute{Required: true, MarkdownDescription: docAddOnID},
					"quantity": schema.Int64Attribute{Required: true, MarkdownDescription: "How many of it.",
						Validators: []validator.Int64{int64validator.AtLeast(1)}},
				}}},

			"name":        fixedText("Name Contabo gave the server, for example `vmd12345`."),
			"tenant_id":   fixedText("Contabo's branch the account belongs to, for example `DE`."),
			"customer_id": fixedText("Customer number of the account."),
			"mac_address": fixedText("MAC address of the network card."),
			"ip_config": schema.SingleNestedAttribute{Computed: true, MarkdownDescription: "Main addresses of the server.",
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
				Attributes:    map[string]schema.Attribute{"v4": address("IPv4 address."), "v6": address("IPv6 address.")}},
			"additional_ips": schema.ListNestedAttribute{Computed: true, MarkdownDescription: "Further addresses that were ordered.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{"v4": address("IPv4 address.")}}},
			"created_date":  fixedText("When the server was ordered."),
			"cancel_date":   text(docCancelDate),
			"data_center":   text("Data centre the server is in, for example `European Union 1`."),
			"region_name":   text("Region in words, for example `European Union`."),
			"product_name":  text("Product in words."),
			"product_type":  text(docProductType),
			"os_type":       text("Kind of operating system, for example `Linux`."),
			"ram_mb":        number("Memory in megabytes."),
			"cpu_cores":     number("Number of CPU cores."),
			"disk_mb":       number("Size of the disk in megabytes."),
			"status":        text(docInstanceStatus),
			"error_message": text("What went wrong, when Contabo reports an error."),
			"v_host_id":     number("Id of the host machine the server runs on."),
			"v_host_number": number("Number of the host machine."),
			"v_host_name":   text("Name of the host machine."),
			"add_ons": schema.ListNestedAttribute{Computed: true, MarkdownDescription: "Paid add-ons the server has.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": number(docAddOnID), "quantity": number("How many of it."),
				}}},
			"gpu_vendor": text("Maker of the graphics card, when the server has one."),
			"gpu_model":  text("Model of the graphics card, when the server has one."),
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{
				Create: true, Update: true,
				CreateDescription: "How long to wait for a new server, for example `90m`. One hour when left out.",
				UpdateDescription: "How long to wait for each step of a change: installing again, starting, stopping. One hour when left out.",
			}),
		},
	}
}

func licenses() []string {
	names := []string{"PleskAdmin", "PleskHost", "PleskPro", "cPanel5", "cPanel30"}
	for accounts := 50; accounts <= 1000; accounts += 50 {
		names = append(names, fmt.Sprintf("cPanel%d", accounts))
	}
	return names
}

// changed reports whether the configuration asks for something else than the
// server was ordered or installed with. A value taken out of the configuration
// is no change, because acting on it would erase a disk or cancel a server for
// nothing. After an import a value missing from the state is no change either:
// Contabo does not report every value, and the imported server most likely has
// what its configuration says.
func changed(before, after attr.Value, imported bool) bool {
	if after.IsNull() || after.IsUnknown() || after.Equal(before) {
		return false
	}
	return !before.IsNull() || (!imported && !empty(after))
}

// empty reports a value that asks for nothing, like leaving it out.
func empty(v attr.Value) bool {
	switch v := v.(type) {
	case types.Bool:
		return !v.ValueBool()
	case types.String:
		return v.ValueString() == ""
	case types.Set:
		return len(v.Elements()) == 0
	}
	return false
}

func (m *instanceResourceModel) mustReinstall(before instanceResourceModel, imported bool) bool {
	return changed(before.ImageID, m.ImageID, imported) || changed(before.ApplicationID, m.ApplicationID, imported) ||
		changed(before.DefaultUser, m.DefaultUser, imported) || changed(before.SSHKeys, m.SSHKeys, imported) ||
		changed(before.RootPassword, m.RootPassword, imported) || changed(before.UserData, m.UserData, imported)
}

// mustReplace names the attributes that can only be ordered with a new server.
func (m *instanceResourceModel) mustReplace(before instanceResourceModel, imported bool) path.Paths {
	var paths path.Paths
	period := before.Period
	if period.IsNull() && !imported {
		period = types.Int64Value(1) // what order asks for when none is given
	}
	for _, a := range []struct {
		name          string
		before, after attr.Value
	}{
		{"product_id", before.ProductID, m.ProductID},
		{"license", before.License, m.License},
		{"period", period, m.Period},
		{"additional_ips_add_on", before.AdditionalIPsAddOn, m.AdditionalIPsAddOn},
		{"custom_image_add_on", before.CustomImageAddOn, m.CustomImageAddOn},
		{"extra_storage_add_on", before.ExtraStorageAddOn, m.ExtraStorageAddOn},
		{"other_add_ons", before.OtherAddOns, m.OtherAddOns},
	} {
		if changed(a.before, a.after, imported) {
			paths = append(paths, path.Root(a.name))
		}
	}
	return paths
}

// installationIsOpen reports whether a value the server is installed with becomes
// known only during the apply.
func (m *instanceResourceModel) installationIsOpen() bool {
	for _, value := range m.installationArguments() {
		if value.IsUnknown() {
			return true
		}
	}
	return false
}

// checkChange refuses what Contabo's API cannot do.
func (m *instanceResourceModel) checkChange(before instanceResourceModel, imported bool, diags *diag.Diagnostics) {
	if changed(before.Region, m.Region, imported) {
		diags.AddAttributeError(path.Root("region"), "The region of a server cannot be changed here",
			fmt.Sprintf("The server is in %s and the configuration says %s. To move it, use contabo_instance_region_change. If it has already "+
				"moved, put %s into the configuration. To cancel it and order a new one in %s, run `tofu taint` with its address first.",
				before.Region.ValueString(), m.Region.ValueString(), before.Region.ValueString(), m.Region.ValueString()))
	}
	for _, a := range []struct {
		name          string
		before, after types.Bool
	}{
		{"private_networking_add_on", before.PrivateNetworkingAddOn, m.PrivateNetworkingAddOn},
		{"backup_add_on", before.BackupAddOn, m.BackupAddOn},
	} {
		if a.before.ValueBool() && !a.after.IsNull() && !a.after.IsUnknown() && !a.after.ValueBool() {
			diags.AddAttributeError(path.Root(a.name), "The add-on cannot be given back",
				"Contabo's API can order this add-on but not cancel it. Cancel it in the customer panel, then take the attribute out of the configuration.")
		}
	}
	if m.mustReinstall(before, imported) && m.ImageID.IsNull() {
		diags.AddAttributeError(path.Root("image_id"), "The image to install is not known",
			"Contabo does not say which image this server was installed from. Set image_id to install it again.")
	}
}

func (r *instanceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state instanceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	mark, diags := req.Private.GetKey(ctx, importedKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	imported := string(mark) == "true"

	var image types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("image_id"), &image)...)
	if state.ImageID.IsNull() && image.IsNull() {
		plan.ImageID = image
	}
	plan.checkChange(state, imported, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueInt64()
	if paths := plan.mustReplace(state, imported); len(paths) > 0 {
		resp.RequiresReplace = append(resp.RequiresReplace, paths...)
		resp.Diagnostics.AddWarning(fmt.Sprintf("Server %d will be cancelled and another one ordered", id),
			fmt.Sprintf("Contabo cannot change %s of an existing server. The new server has other addresses and an empty disk, and the old one "+
				"costs money until the end of its term.", paths))
		return
	}
	lost := lostReinstalls(ctx, req.Private, &resp.Diagnostics)
	var config instanceResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.mustReinstall(state, imported) {
		found := notCarriedOut
		if len(lost) > 0 && !config.installationIsOpen() {
			found, lost = r.decide(ctx, id, lost, config, &resp.Diagnostics)
			// What was found out here goes with the plan, so that applying it does
			// what it announced.
			keepLostReinstalls(ctx, resp.Private, lost, &resp.Diagnostics)
		}
		switch found {
		case notCarriedOut:
			resp.Diagnostics.AddWarning(fmt.Sprintf("Server %d will be installed again and lose its data", id),
				"The planned change takes effect only by installing the server again, which erases its disk.")
		case carriedOut:
			resp.Diagnostics.AddWarning(fmt.Sprintf("Server %d has already been installed again", id),
				"An earlier apply lost the answer to its call, but Contabo carried it out. The planned change only records that: nothing is installed "+
					"and the disk stays as it is.")
		}
	} else if len(lost) > 0 && !lost[len(lost)-1].satisfies(config) {
		l := lost[len(lost)-1]
		resp.Diagnostics.AddWarning(fmt.Sprintf("Server %d may have been installed with other values", id),
			fmt.Sprintf("On %s an apply asked Contabo to install server %d with values that are no longer in the configuration, and the answer was lost "+
				"(request id %s). OpenTofu therefore cannot promise that the server has what the configuration says. Find out on the server or "+
				"in the customer panel. To end this warning, run `tofu state rm` with its address and `tofu import` with its address and %d.",
				l.SentAt.UTC().Format(time.RFC3339), id, l.RequestID, id))
	}
	if imported && plan.adopts(state) {
		resp.Diagnostics.AddWarning(fmt.Sprintf("Values of the imported server %d are taken over unchecked", id),
			"Contabo does not report every value of a server. Those the configuration sets and Contabo does not report are recorded as "+
				"already in effect: nothing is installed or ordered for them.")
	}
}

// adopts reports whether the first apply after an import records a value that
// would otherwise have been acted on.
func (m *instanceResourceModel) adopts(before instanceResourceModel) bool {
	return (m.mustReinstall(before, false) && !m.mustReinstall(before, true)) ||
		len(m.mustReplace(before, false)) > len(m.mustReplace(before, true)) ||
		(before.PrivateNetworkingAddOn.IsNull() && m.PrivateNetworkingAddOn.ValueBool()) ||
		(before.BackupAddOn.IsNull() && m.BackupAddOn.ValueBool())
}

// known is plan if it says anything and what Contabo reports otherwise.
// OpenTofu rejects an apply that ends with another value than was planned.
func known[V attr.Value](plan, reported V) V {
	if plan.IsUnknown() || plan.IsNull() {
		return reported
	}
	return plan
}

// notReported turns the empty values Contabo reports for the login and the
// application into null, because an empty answer can also mean that Contabo
// does not say. It has to be told apart from a real difference, which erases
// the disk.
func notReported(f instanceFields) instanceFields {
	if empty(f.SSHKeys) {
		f.SSHKeys = types.SetNull(types.Int64Type)
	}
	if empty(f.ApplicationID) {
		f.ApplicationID = types.StringNull()
	}
	if empty(f.DefaultUser) {
		f.DefaultUser = types.StringNull()
	}
	return f
}

// powerOf reads the power state off a status. In a status that says nothing
// about it, such as "unknown", the last known state is kept.
func powerOf(status string, last types.String) types.String {
	switch contabo.InstanceStatus(status) {
	case contabo.InstanceStatusRunning, contabo.InstanceStatusRescue, contabo.InstanceStatusResetPassword:
		return types.StringValue(powerRunning)
	case contabo.InstanceStatusStopped:
		return types.StringValue(powerStopped)
	}
	if last.IsUnknown() {
		return types.StringNull()
	}
	return last
}

// report puts a fresh answer from Contabo into the model.
func (m *instanceResourceModel) report(i contabo.InstanceResponse) {
	reported := notReported(instanceFromAPI(i))
	reported.SSHKeys = known(m.SSHKeys, reported.SSHKeys)
	reported.ApplicationID = known(m.ApplicationID, reported.ApplicationID)
	reported.DefaultUser = known(m.DefaultUser, reported.DefaultUser)
	m.instanceFields = reported
	m.PowerState = powerOf(m.Status.ValueString(), m.PowerState)
	if m.StopMethod.IsNull() {
		m.StopMethod = types.StringValue(stopClean)
	}
}

// settle does what report does after a change, keeping every planned value.
func (m *instanceResourceModel) settle(plan instanceResourceModel, i contabo.InstanceResponse) {
	m.report(i)
	m.DisplayName = known(plan.DisplayName, m.DisplayName)
	m.ProductID = known(plan.ProductID, m.ProductID)
	m.Region = known(plan.Region, m.Region)
	m.ImageID = known(plan.ImageID, m.ImageID)
}

func (r *instanceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan instanceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	limit, diags := plan.Timeouts.Create(ctx, defaultInstanceTimeout)
	resp.Diagnostics.Append(diags...)
	order := plan.order(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	call := newOrder()
	reply, err := r.client.CreateInstanceWithResponse(ctx, &contabo.CreateInstanceParams{XRequestId: call.RequestID}, order)
	var created contabo.CreateInstanceResponseData
	if err == nil {
		created, err = made(reply, reply.JSON201, func(e *contabo.CreateInstanceResponse) []contabo.CreateInstanceResponseData { return e.Data })
	}
	if mayHaveOrdered(err) {
		if id := r.findOrder(ctx, limit, call, 0); id != 0 {
			tflog.Warn(ctx, "The answer to an order was lost, but Contabo's audit log names the server", map[string]any{"instance_id": id, "error": err.Error()})
			created, err = contabo.CreateInstanceResponseData{InstanceId: id}, nil
		} else {
			// An object without an id is saved, or the next apply would order again.
			raw, unsaved := withoutUnknowns(req.Plan.Raw)
			if unsaved != nil {
				resp.Diagnostics.AddError("Could not note the order in the state file", unsaved.Error())
			}
			resp.State.Raw = raw
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("error_message"), call.note())...)
			err = fmt.Errorf("%w\n\nContabo may have accepted the order all the same, and its audit log does not show it so far. OpenTofu has noted this "+
				"and will not order another server by itself. Plan again to have it look; if it still cannot tell, it says what to do", err)
		}
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "order the server", err)
		return
	}
	id := created.InstanceId

	// Everything known so far is saved before the waiting starts: the server
	// costs money from here on, and a value missing from the state would later
	// look like a change that erases its disk.
	state := plan
	state.settle(plan, contabo.InstanceResponse{
		InstanceId: id, CustomerId: created.CustomerId, TenantId: contabo.InstanceResponseTenantId(created.TenantId),
		CreatedDate: created.CreatedDate, ImageId: &created.ImageId, OsType: created.OsType, ProductId: created.ProductId,
		Region: created.Region, SshKeys: created.SshKeys, AddOns: created.AddOns, Status: created.Status,
	})
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)

	server, err := r.waitUntil(ctx, limit, id, fmt.Sprintf("the installation of server %d", id), true, isRunning)
	if server.InstanceId != 0 {
		state.settle(plan, server)
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	}
	if err == nil && plan.PowerState.ValueString() == powerStopped {
		server, err = r.power(ctx, limit, id, plan)
		if err == nil {
			state.settle(plan, server)
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		}
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "finish setting up the server", fmt.Errorf("%w\n\nServer %d is ordered and in the state, but marked "+
			"to be replaced: the next apply would cancel it and order another. To keep it, run `tofu untaint` with its address", err, id))
	}
}

func (m *instanceResourceModel) order(ctx context.Context, diags *diag.Diagnostics) contabo.CreateInstanceRequest {
	body := contabo.CreateInstanceRequest{
		Period:        1,
		DisplayName:   m.DisplayName.ValueStringPointer(),
		ImageId:       given(m.ImageID),
		ProductId:     given(m.ProductID),
		Region:        (*contabo.CreateInstanceRequestRegion)(given(m.Region)),
		License:       (*contabo.CreateInstanceRequestLicense)(given(m.License)),
		SshKeys:       setOfIDs(ctx, m.SSHKeys, diags),
		RootPassword:  m.RootPassword.ValueInt64Pointer(),
		UserData:      given(m.UserData),
		DefaultUser:   (*contabo.CreateInstanceRequestDefaultUser)(given(m.DefaultUser)),
		ApplicationId: given(m.ApplicationID),
	}
	if m.DisplayName.IsUnknown() {
		body.DisplayName = nil
	}
	if !m.Period.IsNull() {
		body.Period = m.Period.ValueInt64()
	}

	// Contabo orders an add-on when its field is there and wants an empty
	// object as the value.
	add := func(wanted types.Bool) *map[string]any {
		if !wanted.ValueBool() {
			return nil
		}
		return &map[string]any{}
	}
	addOns := contabo.CreateInstanceAddons{
		PrivateNetworking: add(m.PrivateNetworkingAddOn), Backup: add(m.BackupAddOn),
		AdditionalIps: add(m.AdditionalIPsAddOn), CustomImage: add(m.CustomImageAddOn),
	}
	if !m.ExtraStorageAddOn.IsNull() {
		var storage extraStorageModel
		diags.Append(m.ExtraStorageAddOn.As(ctx, &storage, basetypes.ObjectAsOptions{})...)
		addOns.ExtraStorage = &contabo.ExtraStorageRequest{Ssd: storage.SSD, Nvme: storage.NVMe}
	}
	if !empty(m.OtherAddOns) {
		var others []addOnModel
		diags.Append(m.OtherAddOns.ElementsAs(ctx, &others, false)...)
		requests := make([]contabo.AddOnRequest, 0, len(others))
		for _, other := range others {
			requests = append(requests, contabo.AddOnRequest{Id: other.ID, Quantity: other.Quantity})
		}
		addOns.AddonsIds = &requests
	}
	if addOns != (contabo.CreateInstanceAddons{}) {
		body.AddOns = &addOns
	}
	return body
}

// given is nil for a text that is unknown, null or empty, so that the field is
// left out of the request.
func given(text types.String) *string {
	if text.ValueString() == "" {
		return nil
	}
	return text.ValueStringPointer()
}

func isRunning(status contabo.InstanceStatus) bool { return status == contabo.InstanceStatusRunning }
func isStopped(status contabo.InstanceStatus) bool { return status == contabo.InstanceStatusStopped }

// waitUntil looks at a server until its status satisfies done, and returns the
// server as last seen. A fresh server may not be found at first.
func (r *instanceResource) waitUntil(ctx context.Context, limit time.Duration, id int64, what string, fresh bool, done func(contabo.InstanceStatus) bool) (contabo.InstanceResponse, error) {
	var last contabo.InstanceResponse
	err := waitFor(ctx, limit, what, func(ctx context.Context) (bool, error) {
		current, err := readInstance(ctx, r.client, id)
		if fresh && contabo.IsNotFound(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		fresh, last = false, current
		if done(current.Status) {
			return true, nil
		}
		if current.Status == contabo.InstanceStatusError || current.Status == contabo.InstanceStatusProductNotAvailable {
			reason := ""
			if current.ErrorMessage != nil {
				reason = ": " + *current.ErrorMessage
			}
			return false, fmt.Errorf("server %d has the status %q at Contabo%s", id, current.Status, reason)
		}
		return false, nil
	})
	if err != nil && last.Status != "" {
		err = fmt.Errorf("%w (last status: %s)", err, last.Status)
	}
	return last, err
}

func (r *instanceResource) power(ctx context.Context, limit time.Duration, id int64, plan instanceResourceModel) (contabo.InstanceResponse, error) {
	if plan.PowerState.ValueString() == powerRunning {
		if _, err := r.client.StartWithResponse(ctx, id, &contabo.StartParams{}); err != nil {
			return contabo.InstanceResponse{}, err
		}
		return r.waitUntil(ctx, limit, id, fmt.Sprintf("the start of server %d", id), false, isRunning)
	}
	if plan.StopMethod.ValueString() == stopHard {
		if _, err := r.client.StopWithResponse(ctx, id, &contabo.StopParams{}); err != nil {
			return contabo.InstanceResponse{}, err
		}
		return r.waitUntil(ctx, limit, id, fmt.Sprintf("the stop of server %d", id), false, isStopped)
	}
	if _, err := r.client.ShutdownWithResponse(ctx, id, &contabo.ShutdownParams{}); err != nil {
		return contabo.InstanceResponse{}, err
	}
	server, err := r.waitUntil(ctx, limit, id, fmt.Sprintf("the shutdown of server %d", id), false, isStopped)
	if err != nil {
		err = fmt.Errorf("%w. If its operating system does not react to the power button, set stop_method to \"stop\"", err)
	}
	return server, err
}

// waitForReinstall gives Contabo a dozen looks to leave the status the server
// had before: until the installation has begun, "running" still means the old
// system and "error" the old fault. After that, "running" is believed, in case
// the installation was too quick to be seen.
func (r *instanceResource) waitForReinstall(ctx context.Context, limit time.Duration, id int64, before contabo.InstanceStatus) error {
	looks, begun := 0, false
	what := fmt.Sprintf("the new installation of server %d", id)
	err := waitFor(ctx, limit, what, func(ctx context.Context) (bool, error) {
		current, err := readInstance(ctx, r.client, id)
		if err != nil {
			return false, err
		}
		looks++
		begun = begun || current.Status != before
		return begun || looks >= looksForReinstall, nil
	})
	if err != nil {
		return err
	}
	_, err = r.waitUntil(ctx, limit, id, what, false, isRunning)
	return err
}

func (r *instanceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state instanceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state.ID.IsNull() {
		if !r.stillOpen(ctx, state, &resp.Diagnostics) {
			resp.State.RemoveResource(ctx)
		}
		return
	}
	current, err := readInstance(ctx, r.client, state.ID.ValueInt64())
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the server", err)
		return
	}
	state.report(current)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	if lost := lostReinstalls(ctx, req.Private, &resp.Diagnostics); len(lost) > 0 && lost[len(lost)-1].shownBy(state) {
		keepLostReinstalls(ctx, resp.Private, nil, &resp.Diagnostics)
	}
}

func (r *instanceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state instanceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	mark, diags := req.Private.GetKey(ctx, importedKey)
	resp.Diagnostics.Append(diags...)
	limit, diags := plan.Timeouts.Update(ctx, defaultInstanceTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, imported := state.ID.ValueInt64(), string(mark) == "true"

	if plan.ImageID.IsUnknown() {
		plan.ImageID = state.ImageID
	}
	// Checked again because a value can become known only now.
	plan.checkChange(state, imported, &resp.Diagnostics)
	if paths := plan.mustReplace(state, imported); len(paths) > 0 {
		resp.Diagnostics.AddError("The server would have to be replaced",
			fmt.Sprintf("The new value of %s became known only during the apply, and Contabo cannot change it on an existing server. Plan again.", paths))
	}
	if resp.Diagnostics.HasError() {
		return
	}

	// The state is saved after every step, so that a failure of a later one
	// does not make the next apply order an add-on or erase the disk again.
	save := func() { resp.Diagnostics.Append(resp.State.Set(ctx, &state)...) }

	if changed(state.DisplayName, plan.DisplayName, false) {
		if _, err := r.client.PatchInstanceWithResponse(ctx, id, &contabo.PatchInstanceParams{}, contabo.PatchInstanceRequest{
			DisplayName: plan.DisplayName.ValueStringPointer(),
		}); err != nil {
			apiFailure(&resp.Diagnostics, "rename the server", err)
			return
		}
		state.DisplayName = plan.DisplayName
		save()
	}

	var addOns []string
	if changed(state.PrivateNetworkingAddOn, plan.PrivateNetworkingAddOn, imported) && plan.PrivateNetworkingAddOn.ValueBool() {
		addOns = append(addOns, "private_networking_add_on")
	}
	if changed(state.BackupAddOn, plan.BackupAddOn, imported) && plan.BackupAddOn.ValueBool() {
		addOns = append(addOns, "backup_add_on")
	}
	if err := r.orderAddOns(ctx, limit, id, addOns, req.Private, resp.Private, &resp.Diagnostics); err != nil {
		apiFailure(&resp.Diagnostics, "order the add-ons for the server", err)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	state.PrivateNetworkingAddOn, state.BackupAddOn = plan.PrivateNetworkingAddOn, plan.BackupAddOn
	save()

	if plan.mustReinstall(state, imported) {
		var config instanceResourceModel
		resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
		lost := lostReinstalls(ctx, req.Private, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		found, lost := r.decide(ctx, id, lost, config, &resp.Diagnostics)
		keepLostReinstalls(ctx, resp.Private, lost, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		accepted, err := found == carriedOut, error(nil)
		if accepted {
			err = r.waitForLostReinstall(ctx, limit, id, &state)
		} else {
			var call *lostReinstall
			accepted, call, err = r.reinstall(ctx, limit, state, plan)
			if call != nil {
				keepLostReinstalls(ctx, resp.Private, append(lost, *call), &resp.Diagnostics)
			}
		}
		if accepted {
			// Also when the waiting failed: the disk is erased already, and
			// must not be erased once more after somebody repaired the server.
			state.installed(plan)
			save()
			keepLostReinstalls(ctx, resp.Private, nil, &resp.Diagnostics)
		}
		if err != nil {
			apiFailure(&resp.Diagnostics, "install the server again", err)
			return
		}
		if found != carriedOut {
			state.PowerState = types.StringValue(powerRunning)
		}
	}

	if changed(state.PowerState, plan.PowerState, false) {
		if _, err := r.power(ctx, limit, id, plan); err != nil {
			apiFailure(&resp.Diagnostics, "change the power state of the server", err)
			return
		}
	}

	current, err := readInstance(ctx, r.client, id)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the server after changing it", err)
		return
	}
	done := plan
	done.settle(plan, current)
	done.PowerState = known(plan.PowerState, done.PowerState)
	resp.Diagnostics.Append(resp.State.Set(ctx, &done)...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, importedKey, []byte("false"))...)
}

func (r *instanceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state instanceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Reached only with -refresh=false, because Read refuses as well.
	if state.ID.IsNull() {
		r.stillOpen(ctx, state, &resp.Diagnostics)
		return
	}
	id := state.ID.ValueInt64()
	// Without a date Contabo is left to cancel to the end of the term.
	_, err := r.client.CancelInstanceWithResponse(ctx, id, &contabo.CancelInstanceParams{}, contabo.CancelInstanceRequest{})
	if err == nil || contabo.IsNotFound(err) {
		return
	}
	// A server that was cancelled in the customer panel is refused here, but
	// there is nothing left to do for it.
	if current, readErr := readInstance(ctx, r.client, id); readErr == nil && !current.CancelDate.IsZero() {
		return
	}
	apiFailure(&resp.Diagnostics, "cancel the server", err)
}

func (r *instanceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.ParseInt(strings.TrimSpace(req.ID), 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Not a server id", "A server is imported by its number, for example `tofu import contabo_instance.web 12345`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, importedKey, []byte("true"))...)
}
