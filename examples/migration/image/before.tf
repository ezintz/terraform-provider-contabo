resource "contabo_image" "alpine" {
  name        = "alpine"
  image_url   = "https://example.com/alpine.qcow2"
  os_type     = "Linux"
  version     = "3.23"
  description = "For the web servers"
}
