variable "corporate_ca_pem" {
  description = "PEM-encoded certificate that corporate devices must have installed."
  type        = string
}

resource "cloudconnexa_user_group" "employees" {
  name                 = "employees"
  all_regions_included = true
  connect_auth         = "ON_PRIOR_AUTH"
}

# Every OS block is optional. An omitted block blocks devices running that OS.
resource "cloudconnexa_device_posture" "corporate" {
  name            = "Corporate devices"
  description     = "Managed by Terraform"
  user_groups_ids = [cloudconnexa_user_group.employees.id]

  windows {
    allowed            = true
    antiviruses        = ["MICROSOFT_DEFENDER", "CROWDSTRIKE_FALCON"]
    custom_antiviruses = ["Trend Micro Security"]
    certificate        = var.corporate_ca_pem

    version {
      version   = "10.0.19045"
      condition = "GTE"
    }

    disk_encryption {
      type   = "SPECIFIC_VOLUME"
      volume = "C"
    }

    openvpn_connect_version {
      version   = "3.5.0"
      condition = "GTE"
    }
  }

  macos {
    allowed        = true
    antiviruses    = ["CROWDSTRIKE_FALCON"]
    disk_encrypted = true

    version {
      version   = "14.0"
      condition = "GTE"
    }

    openvpn_connect_version {
      version   = "3.6.1"
      condition = "GTE"
    }

    processes {
      paths     = ["/Applications/Falcon.app", "falcond"]
      condition = "AND"
    }
  }

  linux {
    allowed = true

    kernel_version {
      version   = "6.8.0"
      condition = "GTE"
    }

    distribution {
      name = "ubuntu"
      version {
        version   = "24.04"
        condition = "GTE"
      }
    }

    distribution {
      name = "debian"
    }
  }

  android {
    allowed = true

    version {
      version   = "13"
      condition = "GTE"
    }
  }

  ios {
    allowed = true

    version {
      version   = "17"
      condition = "GTE"
    }

    openvpn_connect_version {
      version   = "3.7.0"
      condition = "GTE"
    }
  }
}

# Linux only: Windows, macOS, Android and iOS devices are blocked.
resource "cloudconnexa_device_posture" "linux_only" {
  name = "Linux workstations"

  linux {
    allowed = true
  }
}
