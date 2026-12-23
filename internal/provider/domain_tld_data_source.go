package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type domainTLDModel struct {
	TLD           types.String              `tfsdk:"tld"`
	Roles         []domainTLDRoleModel      `tfsdk:"roles"`
	Attributes    []domainTLDAttributeModel `tfsdk:"attributes"`
	LocalPresence *domainLocalPresenceModel `tfsdk:"local_presence"`
}

type domainTLDRoleModel struct {
	Role types.String `tfsdk:"role"`
	Min  types.Int64  `tfsdk:"min"`
	Max  types.Int64  `tfsdk:"max"`
}

type domainTLDAttributeModel struct {
	Key        types.String              `tfsdk:"key"`
	Type       types.String              `tfsdk:"type"`
	Required   types.Bool                `tfsdk:"required"`
	Values     []string                  `tfsdk:"values"`
	Roles      []string                  `tfsdk:"roles"`
	Conditions []domainTLDConditionModel `tfsdk:"conditions"`
}

type domainTLDConditionModel struct {
	Field    types.String `tfsdk:"field"`
	Operator types.String `tfsdk:"operator"`
	Values   []string     `tfsdk:"values"`
}

type domainLocalPresenceModel struct {
	Required          types.Bool                `tfsdk:"required"`
	Roles             []string                  `tfsdk:"roles"`
	Requirements      []string                  `tfsdk:"requirements"`
	EligibleCountries []string                  `tfsdk:"eligible_countries"`
	Exemptions        []domainTLDConditionModel `tfsdk:"exemptions"`
}

func domainTLDFromAPI(t contabo.DomainTldContactRequirementsResponse) domainTLDModel {
	texts := func(v []string) []string { return append([]string{}, v...) }
	conditions := func(from []contabo.DomainTldAttributeConditionResponse) []domainTLDConditionModel {
		out := make([]domainTLDConditionModel, 0, len(from))
		for _, c := range from {
			out = append(out, domainTLDConditionModel{
				Field: types.StringValue(c.Field), Operator: types.StringValue(c.Operator), Values: texts(c.Values),
			})
		}
		return out
	}
	m := domainTLDModel{
		TLD:        types.StringValue(t.Tld),
		Roles:      make([]domainTLDRoleModel, 0, len(t.Roles)),
		Attributes: make([]domainTLDAttributeModel, 0, len(t.Attributes)),
	}
	for _, r := range t.Roles {
		m.Roles = append(m.Roles, domainTLDRoleModel{
			Role: types.StringValue(r.Role), Min: types.Int64Value(int64(r.Min)), Max: types.Int64Value(int64(r.Max)),
		})
	}
	for _, a := range t.Attributes {
		m.Attributes = append(m.Attributes, domainTLDAttributeModel{
			Key: types.StringValue(a.Key), Type: types.StringValue(a.Type), Required: types.BoolValue(a.Required),
			Values: texts(a.Values), Roles: texts(a.Roles), Conditions: conditions(a.Conditions),
		})
	}
	if p := t.LocalPresence; p != nil {
		m.LocalPresence = &domainLocalPresenceModel{
			Required: types.BoolValue(p.Required), Roles: texts(p.Roles), Requirements: texts(p.Requirements),
			EligibleCountries: texts(p.EligibleCountries), Exemptions: conditions(p.Exemptions),
		}
	}
	return m
}

func domainTLDAttributes(tldGiven bool) map[string]schema.Attribute {
	texts := func(doc string) schema.ListAttribute {
		return schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: doc}
	}
	conditions := func(doc string) schema.ListNestedAttribute {
		return schema.ListNestedAttribute{
			Computed: true, MarkdownDescription: doc,
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"field":    schema.StringAttribute{Computed: true, MarkdownDescription: "Key of the contact detail that is looked at."},
				"operator": schema.StringAttribute{Computed: true, MarkdownDescription: "`equals`, `not_equals`, `in` or `not_in`."},
				"values":   texts("Values it is compared with."),
			}},
		}
	}
	tld := schema.StringAttribute{Required: tldGiven, Computed: !tldGiven, MarkdownDescription: "The top-level domain without a dot in front, for example `fr` or `co.uk`."}
	if tldGiven {
		tld.Validators = []validator.String{stringvalidator.RegexMatches(regexp.MustCompile(`^[^\s./?#%]+(\.[^\s./?#%]+)*$`),
			"must be a top-level domain without a dot in front, for example fr")}
	}
	return map[string]schema.Attribute{
		"tld": tld,
		"roles": schema.ListNestedAttribute{
			Computed: true, MarkdownDescription: "The contact roles the registry knows. A role that is not listed cannot be set.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"role": schema.StringAttribute{Computed: true, MarkdownDescription: "`registrant` (the `owner` of a `contabo_domain`), `admin`, `tech` or `billing`."},
				"min":  schema.Int64Attribute{Computed: true, MarkdownDescription: "Fewest contacts of this role a domain needs; 0 means none is needed."},
				"max":  schema.Int64Attribute{Computed: true, MarkdownDescription: "Most contacts of this role a domain can have."},
			}},
		},
		"attributes": schema.ListNestedAttribute{
			Computed: true, MarkdownDescription: "Contact details the registry wants on top of the usual ones. Empty when there are none.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"key":        schema.StringAttribute{Computed: true, MarkdownDescription: "The registry's name for the detail, for example `AFNIC_PM_LEGAL_STATUS`."},
				"type":       schema.StringAttribute{Computed: true, MarkdownDescription: "`enum`, `string`, `boolean`, `datetime`, `integer`, `country_code` or `uri_template`."},
				"required":   schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether it must be given when its conditions are met."},
				"values":     texts("Allowed values of an `enum`; empty otherwise."),
				"roles":      texts("Contact roles it applies to."),
				"conditions": conditions("It applies only when all of these are met. Empty means always."),
			}},
		},
		"local_presence": schema.SingleNestedAttribute{
			Computed: true, MarkdownDescription: "Whether a contact must live or do business in certain countries. Not set when the registry has no such rule.",
			Attributes: map[string]schema.Attribute{
				"required":           schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether it is needed to register and keep a domain."},
				"roles":              texts("Contact roles that must meet the rule."),
				"requirements":       texts("What is accepted: `physical_address`, `business_entity` or both."),
				"eligible_countries": texts("Two-letter codes of the countries that count. Empty means the registry names none."),
				"exemptions":         conditions("A contact that meets all of these is exempt."),
			},
		},
	}
}

type domainTLDContactRequirementsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*domainTLDContactRequirementsDataSource)(nil)

func newDomainTLDContactRequirementsDataSource() datasource.DataSource {
	return &domainTLDContactRequirementsDataSource{}
}

func (d *domainTLDContactRequirementsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_domain_tld_contact_requirements"
}

func (d *domainTLDContactRequirementsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "What the contacts of a domain must provide under one top-level domain. Reading fails for a top-level " +
			"domain Contabo does not sell.",
		Attributes: domainTLDAttributes(true),
	}
}

func (d *domainTLDContactRequirementsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config domainTLDModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	reply, err := d.client.GetDomainTldContactRequirementsWithResponse(ctx, config.TLD.ValueString(), &contabo.GetDomainTldContactRequirementsParams{})
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the contact requirements of the top-level domain", err)
		return
	}
	found, err := one(reply.JSON200, func(e *contabo.DomainTldContactRequirementsFindResponse) []contabo.DomainTldContactRequirementsResponse {
		return e.Data
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the contact requirements of the top-level domain", err)
		return
	}
	state := domainTLDFromAPI(found)
	state.TLD = config.TLD
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

type domainTLDsContactRequirementsDataSource struct{ dataSourceClient }

var _ datasource.DataSourceWithConfigure = (*domainTLDsContactRequirementsDataSource)(nil)

func newDomainTLDsContactRequirementsDataSource() datasource.DataSource {
	return &domainTLDsContactRequirementsDataSource{}
}

type domainTLDsModel struct {
	TLDs []domainTLDModel `tfsdk:"tlds"`
}

func (d *domainTLDsContactRequirementsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "contabo_domain_tlds_contact_requirements"
}

func (d *domainTLDsContactRequirementsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Every top-level domain Contabo sells whose contacts must provide more than the usual details. One that " +
			"is not listed needs nothing special, or is not sold; `contabo_domain_tld_contact_requirements` tells which.",
		Attributes: map[string]schema.Attribute{
			"tlds": schema.ListNestedAttribute{
				Computed: true, MarkdownDescription: "The top-level domains, sorted by name.",
				NestedObject: schema.NestedAttributeObject{Attributes: domainTLDAttributes(false)},
			},
		},
	}
}

func (d *domainTLDsContactRequirementsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	reply, err := d.client.ListDomainTldContactRequirementsWithResponse(ctx, &contabo.ListDomainTldContactRequirementsParams{})
	if err == nil && reply.JSON200 == nil {
		err = errNoData
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "list the contact requirements of the top-level domains", err)
		return
	}
	state := domainTLDsModel{TLDs: make([]domainTLDModel, 0, len(reply.JSON200.Data))}
	for _, tld := range reply.JSON200.Data {
		state.TLDs = append(state.TLDs, domainTLDFromAPI(tld))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
