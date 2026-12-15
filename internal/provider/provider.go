// Package provider implements the Terraform provider for Cronice.
package provider

import (
	"context"
	"os"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/BeerSolutions/terraform-provider-cronice/internal/client"
)

var _ provider.Provider = (*croniceProvider)(nil)

// defaultManager is the name that the provider marks its objects with (managed_by), unless manager says otherwise.
const defaultManager = "terraform"

// managerPattern is the rule of Cronice for the name of a manager.
var managerPattern = regexp.MustCompile(`^[A-Za-z0-9][\w\-./]{0,99}$`)

type croniceProvider struct {
	version string
}

type providerModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	APIKey   types.String `tfsdk:"api_key"`
	Headers  types.Map    `tfsdk:"headers"`
	Manager  types.String `tfsdk:"manager"`
}

// providerData is what the provider hands to its resources.
type providerData struct {
	client  *client.Client
	manager string
}

// New returns the provider factory for the given version.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &croniceProvider{version: version}
	}
}

func (p *croniceProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "cronice"
	resp.Version = p.version
}

func (p *croniceProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the events and categories of a Cronice server through its REST API.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional: true,
				Description: "URL of the primary Cronice server, such as `https://cronice.example.com`. " +
					"Can also be set with the `CRONICE_ENDPOINT` environment variable.",
			},
			"api_key": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				Description: "API Key. Planning needs only a valid key. Applying needs the `admin` privilege, as only " +
					"administrators can manage categories and the workload identity and release source of events. " +
					"Can also be set with the `CRONICE_API_KEY` environment variable.",
			},
			"headers": schema.MapAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Sensitive:   true,
				Description: "Extra HTTP headers for every request, such as the credentials of an authenticating " +
					"proxy in front of Cronice.",
			},
			"manager": schema.StringAttribute{
				Optional: true,
				Description: "Name that the provider marks its events and categories with (`managed_by`), so that " +
					"Cronice lets only the API Key that manages this name change or delete them. It must be the " +
					"**Manages** field of the apply key. Defaults to `" + defaultManager + "`. Set another name only " +
					"when several configurations manage objects on one server, each with its own key.",
				Validators: []validator.String{stringvalidator.RegexMatches(managerPattern,
					"must be 1 to 100 letters, digits and _ - . /, starting with a letter or digit")},
			},
		},
	}
}

func (p *croniceProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.Endpoint.IsUnknown() || config.APIKey.IsUnknown() || config.Headers.IsUnknown() || config.Manager.IsUnknown() {
		resp.Diagnostics.AddError("Unknown provider configuration",
			"The endpoint, api_key, headers and manager of the provider must be known when Terraform plans.")
		return
	}

	endpoint := stringOrEnv(config.Endpoint, "CRONICE_ENDPOINT")
	apiKey := stringOrEnv(config.APIKey, "CRONICE_API_KEY")
	if endpoint == "" {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Missing endpoint",
			"Set endpoint in the provider configuration or the CRONICE_ENDPOINT environment variable.")
	}
	if apiKey == "" {
		resp.Diagnostics.AddAttributeError(path.Root("api_key"), "Missing API Key",
			"Set api_key in the provider configuration or the CRONICE_API_KEY environment variable.")
	}
	headers := map[string]string{}
	resp.Diagnostics.Append(config.Headers.ElementsAs(ctx, &headers, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	c, err := client.New(endpoint, apiKey, headers, "terraform-provider-cronice/"+p.version)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Invalid endpoint", err.Error())
		return
	}
	manager := defaultManager
	if !config.Manager.IsNull() {
		manager = config.Manager.ValueString()
	}
	resp.ResourceData = &providerData{client: c, manager: manager}
}

func (p *croniceProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewEventResource,
		NewCategoryResource,
	}
}

func (p *croniceProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return nil
}

func stringOrEnv(value types.String, env string) string {
	if !value.IsNull() {
		return value.ValueString()
	}
	return os.Getenv(env)
}
