package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// auditLog describes one of Contabo's audit logs.
type auditLog struct {
	typeName string // of the data source, for example "contabo_tag_audits"
	of       string // completes "The audit log of …"
	subjects []auditSubject
	// fetch gets one page of the log and returns the answer as Contabo sent
	// it. The generated client has a type of its own per log; reading the raw
	// answer lets one data source serve all of them.
	fetch func(ctx context.Context, client *contabo.ClientWithResponses, filters auditFilters) ([]byte, error)
}

// auditSubject is a field that says which object an entry is about.
type auditSubject struct {
	attribute string // in OpenTofu, for example "tag_id"
	field     string // in Contabo's answer, for example "tagId"
	number    bool   // a number in Contabo's answer; text otherwise
	filter    bool   // the log can be narrowed down by it
	doc       string
}

// auditFilters is what a reader narrows a log down by. number and text hold
// the subjects, by attribute name.
type auditFilters struct {
	page, size           *int64
	number               map[string]*int64
	text                 map[string]*string
	requestID, changedBy *string
	startDate, endDate   *openapi_types.Date
}

// body hands on the raw answer of any generated call.
func body[R interface{ GetBody() []byte }](reply R, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	return reply.GetBody(), nil
}

type auditDataSource struct {
	dataSourceClient
	log auditLog
}

var _ datasource.DataSourceWithConfigure = (*auditDataSource)(nil)

func (d *auditDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = d.log.typeName
}

var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func (d *auditDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	day := []validator.String{stringvalidator.RegexMatches(isoDate, "must be a date such as 2026-12-31")}
	attributes := map[string]schema.Attribute{
		"request_id": schema.StringAttribute{Optional: true, MarkdownDescription: "Only entries made by the API call with this request id."},
		"changed_by": schema.StringAttribute{Optional: true, MarkdownDescription: "Only entries made by the user with this id."},
		"start_date": schema.StringAttribute{Optional: true, Validators: day, MarkdownDescription: "Only entries from this day on, as `YYYY-MM-DD`."},
		"end_date":   schema.StringAttribute{Optional: true, Validators: day, MarkdownDescription: "Only entries up to this day, as `YYYY-MM-DD`."},
	}
	entry := map[string]schema.Attribute{
		"id":          schema.Int64Attribute{Computed: true, MarkdownDescription: "Number of the entry."},
		"action":      schema.StringAttribute{Computed: true, MarkdownDescription: "What happened: `CREATED`, `UPDATED` or `DELETED`. Tag assignments are never `UPDATED`."},
		"timestamp":   schema.StringAttribute{Computed: true, MarkdownDescription: "When it happened."},
		"changed_by":  schema.StringAttribute{Computed: true, MarkdownDescription: "Id of the user who did it."},
		"username":    schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the user who did it."},
		"request_id":  schema.StringAttribute{Computed: true, MarkdownDescription: "Request id of the API call that did it."},
		"trace_id":    schema.StringAttribute{Computed: true, MarkdownDescription: "Trace id of that call."},
		"changes":     schema.StringAttribute{Computed: true, MarkdownDescription: "What changed, as JSON with the values before (`prev`) and after (`new`); read it with `jsondecode`. Null when Contabo recorded none."},
		"tenant_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
		"customer_id": schema.StringAttribute{Computed: true, MarkdownDescription: "Customer number of the account."},
	}
	for _, subject := range d.log.subjects {
		if subject.number {
			entry[subject.attribute] = schema.Int64Attribute{Computed: true, MarkdownDescription: subject.doc}
		} else {
			entry[subject.attribute] = schema.StringAttribute{Computed: true, MarkdownDescription: subject.doc}
		}
		if !subject.filter {
			continue
		}
		only := "Only entries about this one. " + subject.doc
		if subject.number {
			attributes[subject.attribute] = schema.Int64Attribute{Optional: true, MarkdownDescription: only}
		} else {
			attributes[subject.attribute] = schema.StringAttribute{Optional: true, MarkdownDescription: only}
		}
	}
	attributes["entries"] = schema.ListNestedAttribute{
		Computed:            true,
		MarkdownDescription: "The entries found, in the order Contabo returns them.",
		NestedObject:        schema.NestedAttributeObject{Attributes: entry},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "The audit log of " + d.log.of + ": who created, changed or deleted them, and when.",
		Attributes:          attributes,
	}
}

func (d *auditDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	filters := auditFilters{number: map[string]*int64{}, text: map[string]*string{}}
	text := func(attribute string) *string {
		var value types.String
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(attribute), &value)...)
		return value.ValueStringPointer()
	}
	date := func(attribute string) *openapi_types.Date {
		given := text(attribute)
		if given == nil {
			return nil
		}
		day, err := time.Parse(time.DateOnly, *given)
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root(attribute), "Not a date", *given+" is not a day of the calendar.")
			return nil
		}
		return &openapi_types.Date{Time: day}
	}
	filters.requestID, filters.changedBy = text("request_id"), text("changed_by")
	filters.startDate, filters.endDate = date("start_date"), date("end_date")
	for _, subject := range d.log.subjects {
		switch {
		case !subject.filter:
		case subject.number:
			var value types.Int64
			resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(subject.attribute), &value)...)
			filters.number[subject.attribute] = value.ValueInt64Pointer()
		default:
			filters.text[subject.attribute] = text(subject.attribute)
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	entries, err := contabo.All(func(page, size *int64) ([]map[string]json.RawMessage, contabo.PaginationMeta, error) {
		filters.page, filters.size = page, size
		raw, err := d.log.fetch(ctx, d.client, filters)
		if err != nil {
			return nil, contabo.PaginationMeta{}, err
		}
		var answer struct {
			Data       []map[string]json.RawMessage `json:"data"`
			Pagination contabo.PaginationMeta       `json:"_pagination"`
		}
		if err := json.Unmarshal(raw, &answer); err != nil {
			return nil, contabo.PaginationMeta{}, fmt.Errorf("the answer from Contabo is not the JSON its API description promises: %w", err)
		}
		return answer.Data, answer.Pagination, nil
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the audit log", err)
		return
	}

	entryTypes := map[string]attr.Type{
		"id": types.Int64Type, "action": types.StringType, "timestamp": types.StringType,
		"changed_by": types.StringType, "username": types.StringType, "request_id": types.StringType,
		"trace_id": types.StringType, "changes": types.StringType, "tenant_id": types.StringType,
		"customer_id": types.StringType,
	}
	for _, subject := range d.log.subjects {
		entryTypes[subject.attribute] = types.StringType
		if subject.number {
			entryTypes[subject.attribute] = types.Int64Type
		}
	}
	values := make([]attr.Value, 0, len(entries))
	for _, entry := range entries {
		fields := map[string]attr.Value{
			"id":          numberField(entry["id"]),
			"action":      textField(entry["action"]),
			"timestamp":   textField(entry["timestamp"]),
			"changed_by":  textField(entry["changedBy"]),
			"username":    textField(entry["username"]),
			"request_id":  textField(entry["requestId"]),
			"trace_id":    textField(entry["traceId"]),
			"changes":     types.StringNull(),
			"tenant_id":   textField(entry["tenantId"]),
			"customer_id": textField(entry["customerId"]),
		}
		if changes := entry["changes"]; len(changes) > 0 && string(changes) != "null" {
			fields["changes"] = types.StringValue(string(changes))
		}
		for _, subject := range d.log.subjects {
			if subject.number {
				fields[subject.attribute] = numberField(entry[subject.field])
			} else {
				fields[subject.attribute] = textField(entry[subject.field])
			}
		}
		object, diags := types.ObjectValue(entryTypes, fields)
		resp.Diagnostics.Append(diags...)
		values = append(values, object)
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: entryTypes}, values)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The filters go into the state as they were given; only the entries are
	// new.
	resp.State.Raw = req.Config.Raw
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("entries"), list)...)
}

// textField and numberField read one field of an entry. Contabo's description
// marks all of them as required, but a missing one becomes null instead of an
// error: an audit log that cannot be read at all because of one odd entry
// helps nobody.
func textField(raw json.RawMessage) types.String {
	var text string
	if len(raw) == 0 || json.Unmarshal(raw, &text) != nil {
		return types.StringNull()
	}
	return types.StringValue(text)
}

func numberField(raw json.RawMessage) types.Int64 {
	// Ids are whole numbers, but the description calls some of them "number",
	// so they may arrive written as 12345.0.
	number, err := strconv.ParseFloat(string(raw), 64)
	if err != nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(number))
}
