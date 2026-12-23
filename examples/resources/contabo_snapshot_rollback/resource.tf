# Applying this overwrites the disk of server 12345.
#
# The snapshot is named by its id as text and not by a reference to a
# contabo_snapshot: were that snapshot ever made anew, the reference would
# change and roll the server back once more.
resource "contabo_snapshot_rollback" "undo_upgrade" {
  instance_id = 12345
  snapshot_id = "snap1628603855"

  # Change the value to roll back again.
  triggers = {
    run = "1"
  }
}
