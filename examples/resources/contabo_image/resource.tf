resource "contabo_image" "rocky" {
  name        = "Rocky Linux 10.1"
  description = "Rocky Linux for the web servers"
  url         = "https://example.com/images/rocky-10.1-amd64.qcow2"
  os_type     = "Linux"
  version     = "1.12.0"

  timeouts {
    create = "30m"
  }
}
