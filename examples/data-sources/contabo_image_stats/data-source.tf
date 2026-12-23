data "contabo_image_stats" "storage" {}

output "free_image_storage_mb" {
  value = data.contabo_image_stats.storage.free_size_mb
}
