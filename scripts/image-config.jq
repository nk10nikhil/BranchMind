# One Linux/amd64 target per build. Docker save names the configuration
# by digest under either its OCI blob path or the legacy Docker filename.
if type != "array" or length != 1 then error("Expected one saved image") end
| .[0].Config
| if type != "string" then error("Missing saved configuration")
  elif test("^blobs/sha256/[0-9a-f]{64}$") then "sha256:" + split("/")[2]
  elif test("^[0-9a-f]{64}\\.json$") then "sha256:" + split(".")[0]
  else error("Invalid saved configuration digest") end
