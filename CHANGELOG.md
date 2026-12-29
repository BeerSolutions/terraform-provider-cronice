# Changelog

## Unreleased

- `cronice_event`: `keep_state` gives the jobs of an isolated event a private directory that survives runs. Needs Cronice 1.7.0 or later: 1.6.1 and later versions before it refuse the property, so the apply fails, and 1.6.0 accepts it without effect.

## 0.3.0

- Events and categories are marked as managed by the provider (`managed_by`), so Cronice lets only the apply key change or delete them, and its web UI shows them read-only; switching events on and off and running them stay available there. The marker is the new provider setting `manager` (default `terraform`), which must be the **Manages** field of the apply key. Imported objects are marked on the first apply. The new resource attribute `managed` (default `true`) set to `false` takes the marker off, which is the step before a `removed` block with `destroy = false` (see [Removing Objects from Terraform](docs/index.md#removing-objects-from-terraform)). Needs Cronice 1.6.0 or later; older versions ignore the marker, and the apply reports that.

## 0.2.0

- `cronice_event`: `isolated` runs each job of the event as a temporary user of its own (Cronice job isolation), so an event with a workload identity needs no Plugin with a user of its own.

## 0.1.0 (unreleased)

- Resources `cronice_event` and `cronice_category`, with import by ID.
