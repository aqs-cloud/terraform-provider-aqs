data "aqs_regions" "all" {}

output "region_ids" {
  value = data.aqs_regions.all.regions[*].id
}
