resource "contabo_object_storage_bucket" "backup" {
  provider          = contabo-official
  name              = "backup"
  object_storage_id = contabo_object_storage.backup.id
}
