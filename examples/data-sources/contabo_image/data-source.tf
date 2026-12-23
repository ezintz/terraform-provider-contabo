data "contabo_image" "rocky" {
  id = "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d"
}

output "rocky_status" {
  value = data.contabo_image.rocky.status
}
