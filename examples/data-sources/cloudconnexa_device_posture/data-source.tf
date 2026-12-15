data "cloudconnexa_device_posture" "by_name" {
  name = "Corporate devices"
}

data "cloudconnexa_device_posture" "by_id" {
  id = "device-posture-id-here"
}

output "windows_checks" {
  value = data.cloudconnexa_device_posture.by_name.windows
}
