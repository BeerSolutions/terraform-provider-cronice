package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/BeerSolutions/terraform-provider-cronice/internal/client"
)

var (
	_ resource.Resource                = (*categoryResource)(nil)
	_ resource.ResourceWithConfigure   = (*categoryResource)(nil)
	_ resource.ResourceWithImportState = (*categoryResource)(nil)
)

// The highlight colors of the web UI. Cronice treats a category without a color as plain.
var categoryColors = []string{"plain", "red", "green", "blue", "skyblue", "yellow", "purple", "orange"}

type categoryResource struct {
	client  *client.Client
	manager string
}

// NewCategoryResource returns the cronice_category resource.
func NewCategoryResource() resource.Resource {
	return &categoryResource{}
}

type categoryModel struct {
	ID            types.String `tfsdk:"id"`
	Title         types.String `tfsdk:"title"`
	Enabled       types.Bool   `tfsdk:"enabled"`
	Description   types.String `tfsdk:"description"`
	MaxChildren   types.Int64  `tfsdk:"max_children"`
	NotifySuccess types.String `tfsdk:"notify_success"`
	NotifyFail    types.String `tfsdk:"notify_fail"`
	WebHook       types.String `tfsdk:"web_hook"`
	CPULimit      types.Int64  `tfsdk:"cpu_limit"`
	CPUSustain    types.Int64  `tfsdk:"cpu_sustain"`
	MemoryLimit   types.Int64  `tfsdk:"memory_limit"`
	MemorySustain types.Int64  `tfsdk:"memory_sustain"`
	LogMaxSize    types.Int64  `tfsdk:"log_max_size"`
	Color         types.String `tfsdk:"color"`
	Managed       types.Bool   `tfsdk:"managed"`
}

func (r *categoryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_category"
}

func (r *categoryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	optionalString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(""),
			Description: description + " Defaults to empty.",
		}
	}
	optionalInt := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Default:     int64default.StaticInt64(0),
			Validators:  []validator.Int64{int64validator.AtLeast(0)},
			Description: description + " Defaults to `0`.",
		}
	}

	resp.Schema = schema.Schema{
		Description: "A category of Cronice events, with limits and notifications that apply to all of its " +
			"events. Managing categories needs an API Key with the `admin` privilege.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "ID of the category: lowercase letters, digits and underscores. Cronice generates one " +
					"when it is left out. Changing it creates a new category.",
				Validators: []validator.String{stringvalidator.RegexMatches(idPattern, idDescription)},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"title": schema.StringAttribute{
				Required:    true,
				Description: "Display name of the category.",
			},
			"enabled": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
				Description: "Whether the events of the category run. Defaults to `true`.",
			},
			"description":    optionalString("Description of the category."),
			"max_children":   optionalInt("Maximum number of jobs of the category that run at once, 0 for no limit."),
			"notify_success": optionalString("E-mail addresses to notify when a job succeeds, separated by commas."),
			"notify_fail":    optionalString("E-mail addresses to notify when a job fails, separated by commas."),
			"web_hook":       optionalString("URL to call when a job starts and ends."),
			"cpu_limit":      optionalInt("CPU limit of each job in percent of a core, 0 for none."),
			"cpu_sustain":    optionalInt("Seconds over the CPU limit before the job is aborted."),
			"memory_limit":   optionalInt("Memory limit of each job in bytes, 0 for none."),
			"memory_sustain": optionalInt("Seconds over the memory limit before the job is aborted."),
			"log_max_size":   optionalInt("Maximum size of a job log in bytes, 0 for no limit."),
			"color": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("plain"),
				Description: "Highlight color on the schedule: `plain` (the default), `red`, `green`, `blue`, `skyblue`, `yellow`, `purple` or `orange`.",
				Validators:  []validator.String{stringvalidator.OneOf(categoryColors...)},
			},
			"managed": managedSchema("category"),
		},
	}
}

func (r *categoryResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	d := dataFromProvider(req, resp)
	r.client, r.manager = d.client, d.manager
}

func (r *categoryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan categoryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Unlike create_event, create_category does not refuse an ID that exists, and would save a second
	// category with it.
	if !plan.ID.IsUnknown() && !plan.ID.IsNull() {
		_, err := r.client.GetCategory(ctx, plan.ID.ValueString())
		if err == nil {
			resp.Diagnostics.AddError("Creating the category failed",
				"Category ID already exists: "+plan.ID.ValueString()+importHint(plan.ID, "cronice_category"))
			return
		}
		if !client.IsNotFound(err) {
			resp.Diagnostics.AddError("Creating the category failed", err.Error())
			return
		}
	}
	id, err := r.client.CreateCategory(ctx, plan.toAPI(r.manager))
	if err != nil {
		resp.Diagnostics.AddError("Creating the category failed", err.Error())
		return
	}
	// With the ID in the state, a failed read keeps the new category as tainted instead of losing it.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	r.readInto(ctx, id, plan.Managed, &resp.State, &resp.Diagnostics)
}

func (r *categoryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state categoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	category, err := r.client.GetCategory(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading the category failed", err.Error())
		return
	}
	model, err := categoryFromAPI(category, r.manager)
	if err != nil {
		resp.Diagnostics.AddError("Reading the category failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *categoryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan categoryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.UpdateCategory(ctx, plan.toAPI(r.manager)); err != nil {
		resp.Diagnostics.AddError("Updating the category failed", err.Error())
		return
	}
	r.readInto(ctx, plan.ID.ValueString(), plan.Managed, &resp.State, &resp.Diagnostics)
}

func (r *categoryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state categoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteCategory(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Deleting the category failed", err.Error())
	}
}

func (r *categoryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (r *categoryResource) readInto(ctx context.Context, id string, managed types.Bool, state *tfsdk.State, diags *diag.Diagnostics) {
	category, err := r.client.GetCategory(ctx, id)
	if err == nil {
		var model categoryModel
		if model, err = categoryFromAPI(category, r.manager); err == nil {
			diags.Append(state.Set(ctx, &model)...)
			checkManaged(managed, model.Managed, "category", diags)
			return
		}
	}
	diags.AddError("Reading the category after the change failed", err.Error())
}

// toAPI makes the category object of create_category and update_category, with every managed property.
func (m categoryModel) toAPI(manager string) client.Object {
	o := client.Object{
		"title":          m.Title.ValueString(),
		"enabled":        boolInt(m.Enabled),
		"description":    m.Description.ValueString(),
		"max_children":   m.MaxChildren.ValueInt64(),
		"notify_success": m.NotifySuccess.ValueString(),
		"notify_fail":    m.NotifyFail.ValueString(),
		"web_hook":       m.WebHook.ValueString(),
		"cpu_limit":      m.CPULimit.ValueInt64(),
		"cpu_sustain":    m.CPUSustain.ValueInt64(),
		"memory_limit":   m.MemoryLimit.ValueInt64(),
		"memory_sustain": m.MemorySustain.ValueInt64(),
		"log_max_size":   m.LogMaxSize.ValueInt64(),
		"color":          m.Color.ValueString(),
		"managed_by":     managedBy(m.Managed, manager),
	}
	if !m.ID.IsNull() && !m.ID.IsUnknown() {
		o["id"] = m.ID.ValueString()
	}
	return o
}

// categoryFromAPI reads a category of get_categories, with the values that Cronice assumes for missing
// properties.
func categoryFromAPI(o client.Object, manager string) (categoryModel, error) {
	var errs []error
	integer := func(key string) types.Int64 {
		i, err := apiInt(o, key)
		errs = append(errs, err)
		return types.Int64Value(i)
	}
	str := func(key string) types.String { return types.StringValue(apiString(o, key, "")) }

	m := categoryModel{
		ID:            str("id"),
		Title:         str("title"),
		Enabled:       types.BoolValue(apiBool(o, "enabled")),
		Description:   str("description"),
		MaxChildren:   integer("max_children"),
		NotifySuccess: str("notify_success"),
		NotifyFail:    str("notify_fail"),
		WebHook:       str("web_hook"),
		CPULimit:      integer("cpu_limit"),
		CPUSustain:    integer("cpu_sustain"),
		MemoryLimit:   integer("memory_limit"),
		MemorySustain: integer("memory_sustain"),
		LogMaxSize:    integer("log_max_size"),
		Color:         types.StringValue(apiString(o, "color", "plain")),
		Managed:       isManaged(o, manager),
	}
	if err := errors.Join(errs...); err != nil {
		return categoryModel{}, fmt.Errorf("category %s: %w", m.ID.ValueString(), err)
	}
	return m, nil
}
