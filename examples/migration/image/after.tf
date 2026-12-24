resource "contabo_image" "alpine" {
  name        = "alpine"
  url         = "https://example.com/alpine.qcow2"
  os_type     = "Linux"
  version     = "3.23"
  description = "For the web servers"
}

import {
  to = contabo_image.alpine
  id = "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d"
}
