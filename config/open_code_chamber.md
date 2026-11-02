# OpenCode

## Configuration
Configuration for the background service:
```sh
$ opencode service set hostname '127.0.0.1'
$ opencode service set port 4096
$ opencode service set password opencode
```

# OpenChamber

Start:
```sh
OPENCODE_SKIP_START=true OPENCODE_HOST=http://127.0.0.1:4096 OPENCODE_PASSWORD=opencode openchamber
```
