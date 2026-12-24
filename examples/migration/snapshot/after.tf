resource "contabo_instance_snapshot" "before_upgrade" {
  instance_id = contabo_instance.web.id
  name        = "before-upgrade"
  description = "State before the database upgrade"
}

import {
  to = contabo_snapshot.before_upgrade
  id = "100001/snap1628603855" # <instance id>/<snapshot id>
}
