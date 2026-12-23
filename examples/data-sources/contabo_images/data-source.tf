# Contabo's own images whose name contains "ubuntu-24.04".
data "contabo_images" "ubuntu" {
  name           = "ubuntu-24.04"
  standard_image = true
}

output "ubuntu_images" {
  value = { for image in data.contabo_images.ubuntu.images : image.name => image.id }
}
