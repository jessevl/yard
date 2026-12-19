# Metrics fixtures

- `wsl/proc/`: captured with `cat` in the WSL2 test distro (Ubuntu 24.04, kernel 6.18, arm64). `wsl/stat.later` is
  `/proc/stat` read a second after `wsl/proc/stat`. `wsl/sys/` mirrors the sysfs entries of the same distro that the
  source reads (disk and NIC `device` links, link speeds, two hwmon chips).
- `n100/`, `rpi/`, `amd/`: written by hand in the kernel's formats, not captured: an Intel N100 mini PC with coretemp,
  nvme and a Nuvoton fan chip; a Raspberry Pi 4; a Ryzen with k10temp.
- `golden/`: expected parser output. Regenerate with `go test ./internal/metrics -run 'Golden|Hwmon' -update` and
  review the diff.
