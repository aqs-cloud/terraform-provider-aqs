# Changelog

## 0.1.2 (December 12, 2026)

- Fixed: an environment variable whose value is only known during the apply, such as another resource's attribute or a Terraform variable, made the plan fail with "Value Conversion Error". This affected `env` and `secret_env` of `aqs_container` and `variables` and `secret_variables` of `aqs_project_env`.
- Fixed: when one apply changed a project's variables and the settings of one of its containers, the container could keep running with its old settings while Terraform reported the change as done. The two changes are now made one after the other, and a container that is being deployed is waited for before it is updated.

## 0.1.1 (December 12, 2026)

Documentation only: the provider behaves as in 0.1.0.

- The overview page lists everything the provider manages, shows how to create an API token and has a first deployment to copy.
- Resources, data sources and actions are grouped in the registry navigation: Projects, Containers, Boxes, Networking, Storage, Databases and realtime.
- The provider is licensed under the Mozilla Public License 2.0.

## 0.1.0 (December 12, 2026)

First release.

- **Projects**: `aqs_project`, `aqs_project_env`, and the `aqs_project` and `aqs_regions` data sources.
- **Containers**: `aqs_container`, `aqs_volume`, `aqs_container_endpoint`, `aqs_container_domain`.
- **Boxes**: `aqs_box`, `aqs_box_volume`, `aqs_box_port_mapping`, `aqs_box_firewall`, `aqs_box_gateway`, the `aqs_box_images` data source and the `aqs_box_reboot` action.
- **Networking**: `aqs_domain`, `aqs_load_balancer`, `aqs_load_balancer_domain`.
- **Storage**: `aqs_storage_bucket`, `aqs_storage_access_key`, `aqs_storage_api_key`.
- **Databases and realtime**: `aqs_database_instance`, `aqs_database_user`, `aqs_realtime_server`, `aqs_realtime_app` and the `aqs_managed_instance_upgrade` action.
