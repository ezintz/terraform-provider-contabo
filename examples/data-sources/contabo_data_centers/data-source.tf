data "contabo_data_centers" "all" {}

# The regions an object storage can be ordered in.
output "object_storage_regions" {
  value = distinct([
    for center in data.contabo_data_centers.all.data_centers :
    center.region_slug if contains(center.capabilities, "Object-Storage")
  ])
}
