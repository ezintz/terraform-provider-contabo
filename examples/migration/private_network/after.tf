resource "contabo_private_network" "backend" {
  name         = "backend"
  description  = "Web servers to database"
  region       = "EU"
  instance_ids = [contabo_instance.web.id]
}

import {
  to = contabo_private_network.backend
  id = "30001"
}

import {
  to = contabo_private_network_assignment.web
  id = "30001/100001" # <private network id>/<instance id>
}
