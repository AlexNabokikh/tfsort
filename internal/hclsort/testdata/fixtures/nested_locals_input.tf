locals {
  # Lead comment of the attribute
  teams = {
    payments = { # second team
      owner       = "example"
      cost_center = "cc-2"
    }
    "web-platform" = {
      owner       = "example"
      cost_center = "cc-3"
    }
    analytics = { # first team
      owner       = "example"
      cost_center = "cc-1"
    }
  }

  blank_lines = {
    zeta = {
      url = "https://zeta.example.com"
    }

    alpha = {
      url = "https://alpha.example.com"
    }
  }

  trailing_commas = {
    service-b = {
      write = [
        {
          name = "b"
          kind = "example"
        }
      ],
      read = []
    },
    service-a = {
      write = [],
      read  = []
    },
  }

  sections = {
    # Section one
    d = 4
    c = 3
    /* Section two */
    b = 2
    # a = 1
    z = 26
    y = 25
  }

  strings = {
    tmpl = "${var.b}-{literal}-${lookup({ z = 1, a = 2 }, "a")}"
    doc  = <<-EOT
      z = {
      }
      a = 1
    EOT
    colon : "value"
  }

  for_map = {
    for key, def in local.teams :
    key => def
  }

  single_line = { z = 1, a = 2 }
  list_of_maps = [
    {
      z = 1
      a = 2
    },
  ]
  expr_key = {
    (local.z) = 1
    a         = 2
  }
  merged = merge({
    z = 1
    a = 2
  }, {})
}
