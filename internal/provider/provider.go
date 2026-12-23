// Package provider maps Contabo's API onto OpenTofu resources, data sources
// and ephemeral resources.
package provider

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

type contaboProvider struct {
	version string
}

var (
	_ provider.Provider                       = (*contaboProvider)(nil)
	_ provider.ProviderWithEphemeralResources = (*contaboProvider)(nil)
)

func New(version string) func() provider.Provider {
	return func() provider.Provider { return &contaboProvider{version: version} }
}

type providerModel struct {
	ClientID     types.String `tfsdk:"client_id"`
	ClientSecret types.String `tfsdk:"client_secret"`
	APIUser      types.String `tfsdk:"api_user"`
	APIPassword  types.String `tfsdk:"api_password"`
	APIURL       types.String `tfsdk:"api_url"`
	TokenURL     types.String `tfsdk:"token_url"`
}

func (p *contaboProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "contabo"
	resp.Version = p.version
}

func (p *contaboProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages everything Contabo's API offers: servers, snapshots, images, firewalls, " +
			"private networks, object storage, DNS, domains, users and roles.\n\n" +
			"The four credentials are on the [API details page](https://my.contabo.com/api/details) of the " +
			"customer panel. Each is taken from the first place that has it: the argument below, then the " +
			"environment variable, then `~/.cntb.yaml`, the file Contabo's command line tool `cntb` keeps them in.",
		Attributes: map[string]schema.Attribute{
			"client_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Client id. Environment variable: `CONTABO_CLIENT_ID`.",
			},
			"client_secret": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Client secret. Environment variable: `CONTABO_CLIENT_SECRET`.",
			},
			"api_user": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "API user, the e-mail address of the account. Environment variable: `CONTABO_API_USER`.",
			},
			"api_password": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "API password. It is set on the API details page and is not the password of the " +
					"customer panel. Environment variable: `CONTABO_API_PASSWORD`.",
			},
			"api_url": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Address of the API, `" + contabo.DefaultBaseURL + "` unless set. " +
					"Environment variable: `CONTABO_API_URL`.",
			},
			"token_url": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Address the login is sent to, Contabo's login server unless set. " +
					"Environment variable: `CONTABO_TOKEN_URL`.",
			},
		},
	}
}

func (p *contaboProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var options contabo.Options
	type setting struct {
		attribute string
		value     types.String
		env       string
		into      *string
	}
	settings := []setting{
		{"client_id", config.ClientID, "CONTABO_CLIENT_ID", &options.Credentials.ClientID},
		{"client_secret", config.ClientSecret, "CONTABO_CLIENT_SECRET", &options.Credentials.ClientSecret},
		{"api_user", config.APIUser, "CONTABO_API_USER", &options.Credentials.Username},
		{"api_password", config.APIPassword, "CONTABO_API_PASSWORD", &options.Credentials.Password},
		{"api_url", config.APIURL, "CONTABO_API_URL", &options.BaseURL},
		{"token_url", config.TokenURL, "CONTABO_TOKEN_URL", &options.TokenURL},
	}
	for _, s := range settings {
		if s.value.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root(s.attribute), "Value not known yet",
				"The provider has to log in before anything can be planned, so `"+s.attribute+
					"` cannot come from something that only exists after an apply. Give it directly or through "+s.env+".")
			continue
		}
		*s.into = s.value.ValueString()
		if *s.into == "" {
			*s.into = os.Getenv(s.env)
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	if len(options.Credentials.Missing()) > 0 {
		if home, err := os.UserHomeDir(); err == nil {
			file, err := contabo.ReadCntbFile(filepath.Join(home, ".cntb.yaml"))
			if err != nil {
				resp.Diagnostics.AddWarning("Could not read cntb's configuration file", err.Error())
			}
			fill := func(into *string, from string) {
				if *into == "" {
					*into = from
				}
			}
			fill(&options.Credentials.ClientID, file.Credentials.ClientID)
			fill(&options.Credentials.ClientSecret, file.Credentials.ClientSecret)
			fill(&options.Credentials.Username, file.Credentials.Username)
			fill(&options.Credentials.Password, file.Credentials.Password)
			fill(&options.BaseURL, file.BaseURL)
			fill(&options.TokenURL, file.TokenURL)
		}
	}
	if missing := options.Credentials.Missing(); len(missing) > 0 {
		resp.Diagnostics.AddError("Contabo credentials missing",
			"No "+strings.Join(missing, ", ")+" found in the provider block, in the CONTABO_* environment "+
				"variables or in ~/.cntb.yaml. All four are on https://my.contabo.com/api/details.")
		return
	}

	options.UserAgent = "terraform-provider-contabo/" + p.version + " (+https://github.com/ezintz/terraform-provider-contabo)"
	client, err := contabo.New(options)
	if err != nil {
		resp.Diagnostics.AddError("Could not set up the Contabo client", err.Error())
		return
	}
	resp.ResourceData = client
	resp.DataSourceData = client
	resp.EphemeralResourceData = client
}

// objects is what one area of the API adds to the provider.
type objects struct {
	resources   []func() resource.Resource
	dataSources []func() datasource.DataSource
	ephemerals  []func() ephemeral.EphemeralResource
}

// areas lists the areas of Contabo's API. Each has a file area_<name>.go that
// names its resources and data sources, so that work on one area does not
// touch the files of another.
var areas = []func() objects{
	tagObjects,
	secretObjects,
	auditObjects,
	instanceObjects,
	imageObjects,
	networkObjects,
	dnsObjects,
	storageObjects,
	accountObjects,
	domainObjects,
	troubleshootingObjects,
}

func (p *contaboProvider) Resources(context.Context) []func() resource.Resource {
	var all []func() resource.Resource
	for _, area := range areas {
		all = append(all, area().resources...)
	}
	return all
}

func (p *contaboProvider) DataSources(context.Context) []func() datasource.DataSource {
	var all []func() datasource.DataSource
	for _, area := range areas {
		all = append(all, area().dataSources...)
	}
	return all
}

func (p *contaboProvider) EphemeralResources(context.Context) []func() ephemeral.EphemeralResource {
	var all []func() ephemeral.EphemeralResource
	for _, area := range areas {
		all = append(all, area().ephemerals...)
	}
	return all
}
