package provider

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/BeerSolutions/terraform-provider-cronice/internal/client"
)

// Cronice leaves out of an object the properties that were never set, and treats a missing property like its
// zero value (or the documented default). Reading such an object fills in those values, so that an object
// created in the web UI imports without differences.

func apiString(o client.Object, key, def string) string {
	switch v := o[key].(type) {
	case nil:
		return def
	case string:
		return v
	default:
		return fmt.Sprint(v)
	}
}

// apiBool reads a switch, which Cronice saves as 1 or 0, and older clients as true or false.
func apiBool(o client.Object, key string) bool {
	switch v := o[key].(type) {
	case bool:
		return v
	case json.Number:
		return v.String() != "0"
	case string:
		return v != "" && v != "0" && v != "false"
	default:
		return false
	}
}

func apiInt(o client.Object, key string) (int64, error) {
	return toInt(o[key], key)
}

func toInt(value any, key string) (int64, error) {
	switch v := value.(type) {
	case nil:
		return 0, nil
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i, nil
		}
		f, err := v.Float64()
		if err != nil || f != float64(int64(f)) {
			return 0, fmt.Errorf("%s: %q is not an integer", key, v)
		}
		return int64(f), nil
	case string:
		if v == "" {
			return 0, nil
		}
		i, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%s: %q is not an integer", key, v)
		}
		return i, nil
	case bool:
		if v {
			return 1, nil
		}
		return 0, nil
	default:
		return 0, fmt.Errorf("%s: unexpected value %v", key, v)
	}
}

func apiInts(value any, key string) ([]int64, error) {
	list, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("%s: expected a list of numbers, got %v", key, value)
	}
	out := make([]int64, 0, len(list))
	for _, item := range list {
		i, err := toInt(item, key)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, nil
}

func boolInt(b types.Bool) int {
	if b.ValueBool() {
		return 1
	}
	return 0
}

// jsonObject encodes an object of the API, such as the Plugin parameters of an event, in the form of Terraform's
// jsonencode (sorted keys, no spaces, <, > and & escaped). Terraform plans against the string in the state, so an
// imported object compares equal to a configuration that writes the same object with jsonencode.
func jsonObject(value any, key string) (jsontypes.Normalized, error) {
	if value == nil {
		value = map[string]any{}
	}
	if _, ok := value.(map[string]any); !ok {
		return jsontypes.Normalized{}, fmt.Errorf("%s: expected an object, got %v", key, value)
	}
	data, err := json.Marshal(value)
	if err != nil {
		return jsontypes.Normalized{}, fmt.Errorf("%s: %w", key, err)
	}
	return jsontypes.NewNormalizedValue(string(data)), nil
}

// decodeObject decodes a JSON object from the configuration, keeping numbers as they are written.
func decodeObject(value jsontypes.Normalized, key string) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader([]byte(value.ValueString())))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil || out == nil {
		return nil, fmt.Errorf("%s must be a JSON object, such as jsonencode({ script = \"...\" })", key)
	}
	return out, nil
}

// dataFromProvider returns what the provider configured for its resources: the client and the manager name.
func dataFromProvider(req resource.ConfigureRequest, resp *resource.ConfigureResponse) providerData {
	if req.ProviderData == nil {
		return providerData{}
	}
	d, ok := req.ProviderData.(*providerData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("expected *providerData, got %T", req.ProviderData))
		return providerData{}
	}
	return *d
}

// managedBy is the managed_by to send: the provider's manager name, or "" to remove the marker.
func managedBy(managed types.Bool, manager string) string {
	if managed.ValueBool() {
		return manager
	}
	return ""
}

// isManaged tells whether the provider's manager manages the object.
func isManaged(o client.Object, manager string) types.Bool {
	return types.BoolValue(manager != "" && apiString(o, "managed_by", "") == manager)
}

// managedSchema is the managed attribute of the resources.
func managedSchema(kind string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional: true,
		Computed: true,
		Default:  booldefault.StaticBool(true),
		Description: "Whether Cronice marks the " + kind + " as managed by the provider's `manager` (`managed_by`): " +
			"then only the apply key changes or deletes it, and the web UI shows it read-only, while it can " +
			"still be switched on and off and run there. Defaults to `true`; importing an object marks it on the " +
			"first apply. Set it to `false` and apply before you remove the resource with a `removed` block " +
			"and `destroy = false`, or the " + kind + " stays read-only in the web UI.",
	}
}

// checkManaged reports a server that did not save the marker, which Cronice versions without managers ignore.
func checkManaged(want, got types.Bool, kind string, diags *diag.Diagnostics) {
	if want.ValueBool() && !got.ValueBool() {
		diags.AddError("Cronice did not mark the "+kind+" as managed",
			"The provider sent managed_by, but Cronice did not save it. Managing objects needs a Cronice version "+
				"in which an API Key can manage events and categories (the Manages field of the key). Upgrade "+
				"Cronice, or set managed = false.")
	}
}

// importHint points to import when an object with the configured ID may already exist.
func importHint(id types.String, resourceType string) string {
	if id.IsNull() || id.IsUnknown() {
		return ""
	}
	return fmt.Sprintf("\n\nIf %q already exists, import it into the state (an import block, or "+
		"terraform import %s.<name> %s) instead of creating it.", id.ValueString(), resourceType, id.ValueString())
}
