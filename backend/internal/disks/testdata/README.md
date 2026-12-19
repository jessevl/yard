# disks testdata

All `lsblk` files have the JSON form Yard requests: `lsblk --json --bytes --tree --output …`, with the columns of `lsblkArgs` (util-linux 2.37+). Serials and UUIDs in hand-written files are placeholders. When you replace a hand-written file by a capture, keep its name so the tests stay valid.

| File | Source |
|---|---|
| `lsblk-orchard.json` | Hand-written after the example box: an NVMe system disk, two data HDDs, an unformatted disk, a USB backup disk and a snap loop device. |
| `lsblk-legacy.json` | Hand-written in the all-strings format of util-linux before 2.33, to keep the parser tolerant. |
| `lsblk-single.json`, `lsblk-qemu.json`, `lsblk-mixed.json`, `lsblk-sata-only.json` | Hand-written for `SuggestUse`: a one-disk box; a QEMU VM with a virtio `vda` and a passed-through HDD; an NVMe, a SATA SSD, an HDD and a USB disk; two SATA SSDs. |
| `lsblk-synology.json` | Hand-written after a used Synology disk: three md arrays and the group `vg1`, beside an Ubuntu system disk with an LVM root. |
| `lsblk-release-clean.json`, `-lvm-single.json`, `-array-two-disks.json`, `-vg-two-disks.json`, `-lv-mounted.json`, `-swap-md.json`, `-crypt.json`, `-hyphens.json` | Hand-written for the release plan: a blank disk; LVM without RAID; one array and one group that sit on two disks (the same node under both); a mounted logical volume; active swap on an array; an open LUKS mapping; hyphenated group and volume names. |
| `lsblk-release-pv-two-disks.json` | Hand-written from `lsblk-release-clean.json`: two disks with one `LVM2_member` partition each and nothing else. |
| `lsblk-release-captured-raid-lvm.json` | Captured by `scripts/vm-raid.sh` in a QEMU guest (Ubuntu 24.04): loop7 carries two one-member RAID1 arrays, md120 with the group `yardvmvg` and md121 with swap. Not edited. |
| `lsblk-release-captured-pv-novolume.json`, `pvs-captured-novolume.json` | Captured by `scripts/vm-raid.sh` in the same guest with `lsblkArgs` and `pvs --reportformat json -o pv_name,vg_name`, while the group `yardpvvg` has physical volumes on loop10 and loop11 and no logical volume. `lsblk` shows both partitions only as `LVM2_member`; `pvs` names the group. loop8 and loop9 carry physical volumes of no group. Not edited. |
| `smartctl-sata-hdd.json`, `smartctl-sata-ssd.json`, `smartctl-nvme.json`, `smartctl-usb-sat.json`, `smartctl-usb-unknown-bridge.json` | Hand-written after `smartctl -j -a` (smartmontools 7.4), not captured from hardware: a SATA HDD with reallocated sectors, CRC errors and a failed self-test; a SATA SSD; an NVMe SSD; a USB-bridged disk read with `-d sat` while a self-test runs; and the first attempt on that bridge without `-d`. |
