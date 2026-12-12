data "aqs_box_images" "all" {
  project_id = aqs_project.vms.id
}

output "image_ids" {
  value = data.aqs_box_images.all.images[*].id
}
