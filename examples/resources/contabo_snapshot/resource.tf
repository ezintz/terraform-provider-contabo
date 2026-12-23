resource "contabo_snapshot" "before_upgrade" {
  instance_id = 12345
  name        = "before-upgrade"
  description = "State before the database upgrade"
}
