# Boots the rescue system. The next restart boots the installed system again.
resource "contabo_instance_rescue" "web" {
  instance_id = 12345
  ssh_keys    = [67890] # id of a contabo_secret of type "ssh"

  triggers = {
    reason = "file system check"
  }
}
