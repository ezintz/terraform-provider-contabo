package provider

import (
	"context"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/boolvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type domainHandleResource struct{ resourceClient }

var (
	_ resource.ResourceWithConfigure      = (*domainHandleResource)(nil)
	_ resource.ResourceWithImportState    = (*domainHandleResource)(nil)
	_ resource.ResourceWithValidateConfig = (*domainHandleResource)(nil)
)

func newDomainHandleResource() resource.Resource { return &domainHandleResource{} }

func (r *domainHandleResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "contabo_domain_handle"
}

func (r *domainHandleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	fixed := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	replaces := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	text := func(required bool, longest int, doc string) schema.StringAttribute {
		return schema.StringAttribute{
			Required: required, Optional: !required, MarkdownDescription: doc,
			Validators: []validator.String{stringvalidator.LengthBetween(1, longest)},
		}
	}
	replacing := func(a schema.StringAttribute) schema.StringAttribute {
		a.PlanModifiers = replaces
		return a
	}
	number := func() map[string]schema.Attribute {
		return map[string]schema.Attribute{
			"prefix": text(true, 5, "Country prefix, for example `+49`."),
			"number": text(true, 50, "The number without the country prefix."),
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A contact, called handle: the person or organization a domain names as its owner, " +
			"administrator, technical contact or zone contact. A domain needs a handle for each role; one handle may fill all.\n\n" +
			"Some top-level domains ask for more than others; see `contabo_domain_tld_contact_requirements`. " +
			"The data is personal and is kept in the state file.\n\n" +
			"Contabo cannot change the type, the names and the organization of a handle; changing them here makes a new one. " +
			"If domains use the handle, set `lifecycle { create_before_destroy = true }`, so that they are moved to the new " +
			"handle before the old one is deleted. An `alias` must be changed at the same time then, because it can exist only once.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: fixed, MarkdownDescription: "Identifier Contabo gave the handle, for example `CA1234O1`."},
			"handle_type": schema.StringAttribute{
				Required: true, PlanModifiers: replaces,
				MarkdownDescription: "`person` or `organization`. Changing it makes a new handle.",
				Validators:          []validator.String{stringvalidator.OneOf("person", "organization")},
			},
			"alias":        text(false, 255, "Name of your own for the handle. No two handles of the account may have the same."),
			"first_name":   replacing(text(true, 255, "First name. Changing it makes a new handle.")),
			"last_name":    replacing(text(true, 255, "Last name. Changing it makes a new handle.")),
			"organization": replacing(text(false, 255, "Name of the organization. Changing it makes a new handle.")),
			"email":        text(true, 255, "E-mail address. Registries send notices about the domain to it."),
			"gender": schema.StringAttribute{
				Required: true, MarkdownDescription: "`male`, `female`, or `na` for no statement.",
				Validators: []validator.String{stringvalidator.OneOf("male", "female", "na")},
			},
			"address": schema.SingleNestedAttribute{
				Required: true, MarkdownDescription: "Postal address.",
				Attributes: map[string]schema.Attribute{
					"street":        text(true, 255, "Street without the house number."),
					"street_number": text(true, 255, "House number."),
					"zip_code":      text(true, 50, "Postal code."),
					"city":          text(true, 100, "City."),
					"region":        text(false, 255, "State, province or region."),
					"country":       text(true, 100, "Country as its two-letter code, for example `DE`."),
					"siret":         text(false, 255, "SIRET number of a French business."),
				},
			},
			"phone": schema.SingleNestedAttribute{Required: true, MarkdownDescription: "Telephone number.", Attributes: number()},
			"fax":   schema.SingleNestedAttribute{Optional: true, MarkdownDescription: "Fax number.", Attributes: number()},
			"birth_info": schema.SingleNestedAttribute{
				Optional: true, MarkdownDescription: "Date and place of birth, which some registries ask for. At least one value must be given.",
				Attributes: map[string]schema.Attribute{
					"date":     schema.StringAttribute{Optional: true, MarkdownDescription: "Date of birth, for example `1990-05-17`."},
					"city":     text(false, 255, "City of birth."),
					"zip_code": text(false, 50, "Postal code of the city of birth."),
					"country":  text(false, 100, "Country of birth as its two-letter code."),
				},
			},
			"legal_status": schema.StringAttribute{
				Optional: true, Computed: true, PlanModifiers: fixed,
				MarkdownDescription: "Legal status of an organization: `company`, `association` or `other`. `.fr` domains need it. " +
					"Contabo sets `company` when it is left out of a new handle. Not allowed for a person.",
				Validators: []validator.String{stringvalidator.OneOf("company", "association", "other")},
			},
			"nic_it_entity_type": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Kind of owner, needed for `.it` domains: `natural_person`, `individual_firm`, `non_profit`, " +
					"`public_org`, `other`, `company` or `foreign_legal_entity`.",
				Validators: []validator.String{stringvalidator.OneOf("natural_person", "individual_firm", "non_profit",
					"public_org", "other", "company", "foreign_legal_entity")},
			},
			"pin": schema.StringAttribute{
				Optional: true, Sensitive: true,
				MarkdownDescription: "Italian tax code or VAT number of the owner, needed for `.it` domains. Stored in the state file.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"sidn_legal_form":        text(false, 255, "Legal form for `.nl` domains, for example `BV`, `NV` or `VOF`."),
			"sidn_legal_form_reg_no": text(false, 255, "Number in the Dutch trade register (KvK) for `.nl` domains."),
			"is_default": schema.BoolAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "`true` makes this the default handle. Leave it out otherwise: Contabo has no " +
					"call to take the mark away, it moves when another handle becomes the default. Set it on one handle only.",
				Validators: []validator.Bool{boolvalidator.Equals(true)},
			},
			"tenant_id":   schema.StringAttribute{Computed: true, PlanModifiers: fixed, MarkdownDescription: "Contabo's branch the account belongs to, for example `DE`."},
			"customer_id": schema.StringAttribute{Computed: true, PlanModifiers: fixed, MarkdownDescription: "Customer number of the account."},
		},
	}
}

func (r *domainHandleResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var kind, legal, date types.String
	var birth types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("handle_type"), &kind)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("legal_status"), &legal)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("birth_info"), &birth)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if kind.ValueString() == "person" && !legal.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("legal_status"), "A person has no legal status",
			"Contabo ignores legal_status for a person, so it could never take effect. Remove it.")
	}
	if birth.IsNull() || birth.IsUnknown() {
		return
	}
	given := false
	for _, v := range birth.Attributes() {
		given = given || !v.IsNull()
	}
	if !given {
		resp.Diagnostics.AddAttributeError(path.Root("birth_info"), "Empty birth_info", "Give at least one value or remove birth_info.")
	}
	date, _ = birth.Attributes()["date"].(types.String)
	if !date.IsNull() && !date.IsUnknown() {
		if _, err := time.Parse(time.DateOnly, date.ValueString()); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("birth_info").AtName("date"), "Not a date",
				"Write the date as year, month and day, for example 1990-05-17.")
		}
	}
}

// settle completes the plan with what Contabo decides. The configured values
// are kept as written: should Contabo tidy one up (a phone prefix, a country),
// the next refresh shows it, whereas a different value here would make OpenTofu
// call the new handle broken and replace it.
func (m *domainHandleModel) settle(current domainHandleModel) {
	m.ID, m.TenantID, m.CustomerID = current.ID, current.TenantID, current.CustomerID
	if m.LegalStatus.IsUnknown() {
		m.LegalStatus = current.LegalStatus
	}
	if m.IsDefault.IsUnknown() {
		m.IsDefault = current.IsDefault
	}
}

func (r *domainHandleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainHandleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	birth := plan.BirthInfo.toAPI(&resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	reply, err := r.client.CreateHandleWithResponse(ctx, &contabo.CreateHandleParams{}, contabo.HandleCreateRequest{
		HandleType: contabo.HandleCreateRequestHandleType(plan.HandleType.ValueString()),
		Alias:      plan.Alias.ValueStringPointer(), FirstName: plan.FirstName.ValueString(), LastName: plan.LastName.ValueString(),
		Organization: plan.Organization.ValueStringPointer(), Email: plan.Email.ValueString(),
		Gender: contabo.HandleCreateRequestGender(plan.Gender.ValueString()), BirthInfo: birth,
		Address: plan.Address.toAPI(), Phone: *plan.Phone.toAPI(), Fax: plan.Fax.toAPI(),
		LegalStatus:     (*contabo.HandleCreateRequestLegalStatus)(domainKnown(plan.LegalStatus)),
		NicItEntityType: plan.NicItEntityType.ValueStringPointer(), Pin: plan.Pin.ValueStringPointer(),
		SidnLegalForm: plan.SidnLegalForm.ValueStringPointer(), SidnLegalFormRegNo: plan.SidnLegalFormRegNo.ValueStringPointer(),
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the domain handle", err)
		return
	}
	created, err := made(reply, reply.JSON201, func(e *contabo.HandleCreateResponse) []contabo.HandleResponse { return e.Data })
	if err != nil {
		apiFailure(&resp.Diagnostics, "create the domain handle", err)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.HandleId)...)

	if plan.IsDefault.ValueBool() {
		r.makeDefault(ctx, created.HandleId, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	current, err := readDomainHandle(ctx, r.client, created.HandleId)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the domain handle after creating it", err)
		return
	}
	plan.settle(current)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *domainHandleResource) makeDefault(ctx context.Context, id string, diags *diag.Diagnostics) {
	if _, err := r.client.SetDefaultHandleWithResponse(ctx, id, &contabo.SetDefaultHandleParams{}); err != nil {
		apiFailure(diags, "make the domain handle the default", err)
	}
}

func (r *domainHandleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := readDomainHandle(ctx, r.client, id.ValueString())
	if contabo.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the domain handle", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *domainHandleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state domainHandleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	birth := plan.BirthInfo.toAPI(&resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.UpdateHandleWithResponse(ctx, id, &contabo.UpdateHandleParams{}, contabo.HandlePatchRequest{
		Alias: plan.Alias.ValueStringPointer(), Email: plan.Email.ValueString(),
		Gender: contabo.HandlePatchRequestGender(plan.Gender.ValueString()), BirthInfo: birth,
		Address: plan.Address.toAPI(), Phone: *plan.Phone.toAPI(), Fax: plan.Fax.toAPI(),
		LegalStatus:     (*contabo.HandlePatchRequestLegalStatus)(domainKnown(plan.LegalStatus)),
		NicItEntityType: plan.NicItEntityType.ValueStringPointer(), Pin: plan.Pin.ValueStringPointer(),
		SidnLegalForm: plan.SidnLegalForm.ValueStringPointer(), SidnLegalFormRegNo: plan.SidnLegalFormRegNo.ValueStringPointer(),
	})
	if err != nil {
		apiFailure(&resp.Diagnostics, "change the domain handle", err)
		return
	}
	if plan.IsDefault.ValueBool() && !state.IsDefault.ValueBool() {
		r.makeDefault(ctx, id, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	current, err := readDomainHandle(ctx, r.client, id)
	if err != nil {
		apiFailure(&resp.Diagnostics, "read the domain handle after changing it", err)
		return
	}
	plan.settle(current)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *domainHandleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.RemoveHandleWithResponse(ctx, id.ValueString(), &contabo.RemoveHandleParams{})
	if err != nil && !contabo.IsNotFound(err) {
		apiFailure(&resp.Diagnostics, "delete the domain handle", err)
	}
}

var domainHandleID = regexp.MustCompile(`^[0-9A-Za-z_-]+$`)

func (r *domainHandleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !domainHandleID.MatchString(req.ID) {
		resp.Diagnostics.AddError("Not a handle id",
			"A domain handle is imported by its id, for example `tofu import contabo_domain_handle.owner CA1234O1`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

// domainKnown is nil for a value OpenTofu does not know yet, where
// ValueStringPointer would send an empty text.
func domainKnown(v types.String) *string {
	if v.IsUnknown() {
		return nil
	}
	return v.ValueStringPointer()
}

func (a domainHandleAddressModel) toAPI() contabo.HandleAddress {
	return contabo.HandleAddress{
		Street: a.Street.ValueString(), StreetNumber: a.StreetNumber.ValueString(), ZipCode: a.ZipCode.ValueString(),
		City: a.City.ValueString(), Region: a.Region.ValueStringPointer(), Country: a.Country.ValueString(),
		Siret: a.Siret.ValueStringPointer(),
	}
}

func (p *domainHandlePhoneModel) toAPI() *contabo.HandlePhone {
	if p == nil {
		return nil
	}
	return &contabo.HandlePhone{Prefix: p.Prefix.ValueString(), Number: p.Number.ValueString()}
}

func (b *domainHandleBirthModel) toAPI(diags *diag.Diagnostics) *contabo.HandleBirthInfo {
	if b == nil {
		return nil
	}
	info := &contabo.HandleBirthInfo{
		City: b.City.ValueStringPointer(), ZipCode: b.ZipCode.ValueStringPointer(), Country: b.Country.ValueStringPointer(),
	}
	if !b.Date.IsNull() {
		date, err := time.Parse(time.DateOnly, b.Date.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("birth_info").AtName("date"), "Not a date", err.Error())
			return nil
		}
		info.Date = &date
	}
	return info
}
