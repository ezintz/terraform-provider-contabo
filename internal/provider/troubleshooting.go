package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dataschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// What checks, check collections and remedies share: each is started, runs for
// a while, ends with one of the same statuses, and stays on record. "Run"
// stands for any of the three.

const runLimit = 30 * time.Minute

var runStatuses = []string{"queued", "running", "skipped", "cancelled", "failed", "warn", "successful"}

// runFinished treats a status it does not know as unfinished: waiting too long
// ends at the time limit, while stopping early would report a result that is
// not one.
func runFinished(status types.String) bool {
	switch status.ValueString() {
	case "skipped", "cancelled", "failed", "warn", "successful":
		return true
	}
	return false
}

// waitForRun reads until the run is finished. It returns the last state it saw
// even when it fails, or started if it saw none.
func waitForRun[M any](ctx context.Context, limit time.Duration, what string, started M,
	status func(M) types.String, read func(context.Context) (M, error)) (M, error) {
	current := started
	err := waitFor(ctx, limit, what, func(ctx context.Context) (bool, error) {
		seen, err := read(ctx)
		if err != nil {
			return false, err
		}
		current = seen
		return runFinished(status(current)), nil
	})
	if err != nil {
		err = fmt.Errorf("%w (last status: %s)", err, status(current).ValueString())
	}
	return current, err
}

// cancelRun stops a run that is still going and leaves a finished one alone.
func cancelRun(ctx context.Context, status func(context.Context) (types.String, error), cancel func(context.Context) error) error {
	was, err := status(ctx)
	if contabo.IsNotFound(err) || err == nil && runFinished(was) {
		return nil
	}
	if err != nil {
		return err
	}
	err = cancel(ctx)
	if err == nil || contabo.IsNotFound(err) {
		return nil
	}
	// It may have finished by itself just before the cancelling arrived, and
	// then there is nothing left to stop.
	if now, again := status(ctx); contabo.IsNotFound(again) || again == nil && runFinished(now) {
		return nil
	}
	return err
}

var runCancelBody = contabo.CancelRequest{Status: runPtr(contabo.CancelRequestStatusCancelled)}

func runPtr[T any](v T) *T { return &v }

// The API description calls the ids of runs "number", for which the generated
// client uses float64. That is exact only up to 16,777,216, and above it the
// client would read, or cancel, the wrong run. If Contabo counts the runs of
// all customers together, their ids may well be that large. The functions below
// therefore write ids into the request themselves and read them from the raw
// answer. Ids of templates stay with the generated client and are limited to
// what it can tell apart: a template is made by Contabo, and there are few.

const largestTemplateID = 1 << 24

func runPath(id types.Int64) contabo.RequestEditorFn {
	return func(_ context.Context, req *http.Request) error {
		req.URL.Path = path.Dir(req.URL.Path) + "/" + strconv.FormatInt(id.ValueInt64(), 10)
		req.URL.RawPath = ""
		return nil
	}
}

func runQuery(name string, id types.Int64) contabo.RequestEditorFn {
	return func(_ context.Context, req *http.Request) error {
		if !id.IsNull() {
			query := req.URL.Query()
			query.Set(name, strconv.FormatInt(id.ValueInt64(), 10))
			req.URL.RawQuery = query.Encode()
		}
		return nil
	}
}

func runBody(v any) (contentType string, body io.Reader) {
	// Only maps of texts and whole numbers are passed in, which always encode.
	text, _ := json.Marshal(v)
	return "application/json", strings.NewReader(string(text))
}

// runAnswer decodes the raw answer of a call into types that hold ids exactly.
func runAnswer[T any](raw []byte, err error) ([]T, contabo.PaginationMeta, error) {
	var answer struct {
		Data       []T                    `json:"data"`
		Pagination contabo.PaginationMeta `json:"_pagination"`
	}
	if err != nil {
		return nil, answer.Pagination, err
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, answer.Pagination, fmt.Errorf("the answer from Contabo is not what its API description promises: %w", err)
	}
	return answer.Data, answer.Pagination, nil
}

func oneRun[T any](raw []byte, err error) (T, error) {
	var none T
	items, _, err := runAnswer[T](raw, err)
	if err != nil {
		return none, err
	}
	if len(items) == 0 {
		return none, errNoData
	}
	return items[0], nil
}

// runNumber is a whole number that may arrive written as 12345.0, or as null
// where the description promises a number.
type runNumber float64

func (n runNumber) value() types.Int64 { return types.Int64Value(int64(n)) }

// orNull is for the id of something that need not exist. The description marks
// it as required all the same, so Contabo may answer 0 for "none".
func (n runNumber) orNull() types.Int64 {
	if n == 0 {
		return types.Int64Null()
	}
	return n.value()
}

type remedyTemplateModel struct {
	ID          types.Int64  `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
}

func remedyTemplatesFromAPI(templates []contabo.RemedyTemplateSummary) []remedyTemplateModel {
	models := make([]remedyTemplateModel, 0, len(templates))
	for _, template := range templates {
		models = append(models, remedyTemplateModel{
			ID:          types.Int64Value(int64(template.Id)),
			Name:        types.StringValue(string(template.Name)),
			Description: types.StringValue(string(template.Description)),
		})
	}
	return models
}

// runListOf turns models into a list value. A list field cannot simply be a Go
// slice in the model of a resource, because it is unknown while planning.
func runListOf[T any](attributes map[string]dataschema.Attribute, models []T, diags *diag.Diagnostics) types.List {
	list, problems := types.ListValueFrom(context.Background(), runElementType(attributes), models)
	diags.Append(problems...)
	return list
}

func runElementType(attributes map[string]dataschema.Attribute) attr.Type {
	return dataschema.NestedAttributeObject{Attributes: attributes}.Type()
}

func runNestedList(doc string, attributes map[string]dataschema.Attribute) dataschema.ListNestedAttribute {
	return dataschema.ListNestedAttribute{
		Computed: true, MarkdownDescription: doc,
		NestedObject: dataschema.NestedAttributeObject{Attributes: attributes},
	}
}

func remedyTemplateAttributes() map[string]dataschema.Attribute {
	return map[string]dataschema.Attribute{
		"id": dataschema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the remedy template, for `remedy_template_id` of a `contabo_remedy`."},
		"name": dataschema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's key for the name of the remedy, " +
			"for example `instance_restart_remedy_name`, `instance_firewall_detach_remedy_name` or `instance_live_migration_remedy_name`."},
		"description": dataschema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's key for the description of the remedy, for example `instance_restart_remedy_description`."},
	}
}

const runStatusDoc = "`queued` or `running` while it is not finished; then `successful`, `warn`, `failed`, `skipped` or `cancelled`."

// runAttributes are the fields all three have.
func runAttributes(what string, idGiven bool) map[string]dataschema.Attribute {
	return map[string]dataschema.Attribute{
		"id":            dataschema.Int64Attribute{Required: idGiven, Computed: !idGiven, MarkdownDescription: "Number Contabo gave the " + what + "."},
		"object_type":   dataschema.StringAttribute{Computed: true, MarkdownDescription: "What kind of object it is about. Contabo knows only `vserver`, a server."},
		"object_id":     dataschema.StringAttribute{Computed: true, MarkdownDescription: "Number of the server, as text."},
		"status":        dataschema.StringAttribute{Computed: true, MarkdownDescription: runStatusDoc},
		"internal":      dataschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether Contabo hides the " + what + " in the customer panel."},
		"created_date":  dataschema.StringAttribute{Computed: true, MarkdownDescription: "When the " + what + " was started."},
		"modified_date": dataschema.StringAttribute{Computed: true, MarkdownDescription: "When the " + what + " last changed."},
		"tenant_id":     dataschema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
		"customer_id":   dataschema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
	}
}

// runResourceAttributes turns the description of something that is read into
// that of the resource which starts it: every value becomes one that never
// changes again, and what can be chosen is laid on top.
func runResourceAttributes(read map[string]dataschema.Attribute, chosen map[string]schema.Attribute, again string) map[string]schema.Attribute {
	attributes := map[string]schema.Attribute{
		"object_type": schema.StringAttribute{
			Optional: true, Computed: true,
			Default:             stringdefault.StaticString("vserver"),
			MarkdownDescription: "What kind of object it is about. Contabo knows only `vserver`, a server, which is the default.",
			Validators:          []validator.String{stringvalidator.OneOf("vserver")},
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"object_id": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Number of the server. Changing it " + again + ".",
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"triggers": schema.MapAttribute{
			Optional: true, ElementType: types.StringType,
			MarkdownDescription: "Any text values. Changing one " + again + ".",
			PlanModifiers:       []planmodifier.Map{mapplanmodifier.RequiresReplace()},
		},
	}
	for name, attribute := range chosen {
		attributes[name] = attribute
	}
	for name, attribute := range read {
		if _, ok := attributes[name]; !ok {
			attributes[name] = runKept(attribute)
		}
	}
	return attributes
}

func runKept(read dataschema.Attribute) schema.Attribute {
	doc := read.GetMarkdownDescription()
	switch read := read.(type) {
	case dataschema.Int64Attribute:
		return schema.Int64Attribute{Computed: true, MarkdownDescription: doc, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}}
	case dataschema.BoolAttribute:
		return schema.BoolAttribute{Computed: true, MarkdownDescription: doc, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}}
	case dataschema.ListNestedAttribute:
		nested := map[string]schema.Attribute{}
		for name, attribute := range read.NestedObject.Attributes {
			nested[name] = runReadOnly(attribute)
		}
		return schema.ListNestedAttribute{
			Computed: true, MarkdownDescription: doc,
			PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			NestedObject:  schema.NestedAttributeObject{Attributes: nested},
		}
	default:
		return schema.StringAttribute{Computed: true, MarkdownDescription: doc, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
	}
}

// runReadOnly is runKept without the plan modifiers, which belong on the
// outermost list only: inside it they would compare elements by position.
func runReadOnly(read dataschema.Attribute) schema.Attribute {
	switch kept := runKept(read).(type) {
	case schema.Int64Attribute:
		kept.PlanModifiers = nil
		return kept
	case schema.BoolAttribute:
		kept.PlanModifiers = nil
		return kept
	case schema.ListNestedAttribute:
		kept.PlanModifiers = nil
		return kept
	case schema.StringAttribute:
		kept.PlanModifiers = nil
		return kept
	default:
		return kept
	}
}

func runTemplateIDAttribute(doc string) schema.Int64Attribute {
	return schema.Int64Attribute{
		Required: true, MarkdownDescription: doc,
		Validators:    []validator.Int64{int64validator.Between(1, largestTemplateID)},
		PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
	}
}

func runCollectionIDAttribute(doc string) schema.Int64Attribute {
	return schema.Int64Attribute{
		Optional: true, Computed: true, MarkdownDescription: doc,
		Validators: []validator.Int64{int64validator.AtLeast(1)},
		PlanModifiers: []planmodifier.Int64{
			int64planmodifier.UseStateForUnknown(), int64planmodifier.RequiresReplaceIfConfigured(),
		},
	}
}

func runTimeouts(ctx context.Context, what string) map[string]schema.Block {
	return map[string]schema.Block{"timeouts": timeouts.Block(ctx, timeouts.Opts{
		Create:            true,
		CreateDescription: "How long to wait for the " + what + " to finish, for example `10m`. Thirty minutes if left out.",
	})}
}

// chosenRunValue keeps what the configuration says over what Contabo answers. Every
// such value starts the run again when it changes, and a mere difference in
// how Contabo writes it back must not do that.
func chosenRunValue[V attr.Value](configured, answered V) V {
	if configured.IsNull() || configured.IsUnknown() {
		return answered
	}
	return configured
}

// updateRunTimeouts is the only change that does not start a run again: it
// concerns nothing but OpenTofu.
func updateRunTimeouts(req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.State.Raw = req.Plan.Raw
}

func importRunID(id, object, example string, diags *diag.Diagnostics) int64 {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n < 1 {
		diags.AddError("Not the number of a "+object,
			fmt.Sprintf("A %s is imported by its number, for example `tofu import %s 12345`.", object, example))
	}
	return n
}

// The filters every list call offers.
type runFilters struct {
	ObjectType            types.String `tfsdk:"object_type"`
	ObjectID              types.String `tfsdk:"object_id"`
	CreationStartTime     types.String `tfsdk:"creation_start_time"`
	CreationEndTime       types.String `tfsdk:"creation_end_time"`
	ModificationStartTime types.String `tfsdk:"modification_start_time"`
	ModificationEndTime   types.String `tfsdk:"modification_end_time"`
}

func runFilterAttributes(what string) map[string]dataschema.Attribute {
	at := func(doc string) dataschema.StringAttribute {
		return dataschema.StringAttribute{
			Optional: true, Validators: []validator.String{runMomentValidator{}},
			MarkdownDescription: "Only " + what + " " + doc + ", as `2026-12-31T06:00:00Z`.",
		}
	}
	return map[string]dataschema.Attribute{
		"object_type": dataschema.StringAttribute{
			Optional: true, Validators: []validator.String{stringvalidator.OneOf("vserver")},
			MarkdownDescription: "Only " + what + " for this kind of object. Contabo knows only `vserver`, a server.",
		},
		"object_id":               dataschema.StringAttribute{Optional: true, MarkdownDescription: "Only " + what + " of the server with this number."},
		"creation_start_time":     at("created at this time or later"),
		"creation_end_time":       at("created at this time or earlier"),
		"modification_start_time": at("last changed at this time or later"),
		"modification_end_time":   at("last changed at this time or earlier"),
	}
}

func runTemplateIDFilter(doc string) dataschema.Int64Attribute {
	return dataschema.Int64Attribute{
		Optional: true, MarkdownDescription: doc,
		Validators: []validator.Int64{int64validator.Between(1, largestTemplateID)},
	}
}

func runStatusFilter(what string) dataschema.StringAttribute {
	return dataschema.StringAttribute{
		Optional: true, Validators: []validator.String{stringvalidator.OneOf(runStatuses...)},
		MarkdownDescription: "Only " + what + " with this status: `" + strings.Join(runStatuses, "`, `") + "`.",
	}
}

type runMomentValidator struct{}

func (runMomentValidator) Description(context.Context) string {
	return "must be a time such as 2026-12-31T06:00:00Z"
}

func (v runMomentValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v runMomentValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Not a time", req.ConfigValue.ValueString()+" "+v.Description(ctx)+".")
	}
}

// runMoment converts a time the validator has already accepted.
func runMoment(text types.String) *time.Time {
	at, err := time.Parse(time.RFC3339, text.ValueString())
	if err != nil {
		return nil
	}
	return &at
}

func runTime(at time.Time) types.String { return types.StringValue(at.Format(time.RFC3339Nano)) }

// runEnumFilter converts a filter into the type the generated client has for it.
func runEnumFilter[T ~string](text types.String) *T {
	if text.IsNull() {
		return nil
	}
	return runPtr(T(text.ValueString()))
}

func runTemplateFilter(id types.Int64) *float64 {
	if id.IsNull() {
		return nil
	}
	return runPtr(float64(id.ValueInt64()))
}
