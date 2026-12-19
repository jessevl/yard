/**
 * @file storageAgree.test.tsx
 * @description The example box's disks (two data disks, the system disk, a plugged-in backup disk): the Overview's Storage tile and the Storage page's hero give the same total, the same used and the same free, because both read one sum (lib/serverTotals).
 */
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Disk, MapDisk, StorageMap } from "@/api";
import { ServerHero } from "@/features/storage/ServerHero";
import { useDisksStore } from "@/stores/disksStore";
import { StatTiles } from "./StatTiles";

vi.mock("@frameer/shell/AppLink", () => ({
  AppLink: ({
    href,
    children,
  }: {
    href: string;
    children?: React.ReactNode;
  }) => <a href={href}>{children}</a>,
}));

const disk = (
  serial: string,
  name: string,
  role: Disk["role"],
  used: number,
  size: number,
) =>
  ({
    serial,
    name,
    role,
    new: false,
    attached: true,
    mounted: true,
    ejected: false,
    health: "ok",
    usage: { used, size, free: size - used },
  }) as unknown as Disk;
const mapDisk = (
  serial: string,
  name: string,
  role: MapDisk["role"],
  bytes: number,
  free: number,
): MapDisk => ({
  serial,
  name,
  role,
  use: [],
  bytes,
  free,
  attached: true,
  mounted: true,
  parts: [],
  ifLost: "",
});
const disks = [
  disk("S", "system", "system", 0.4e12, 1e12),
  disk("A", "data1", "data", 7e12, 8e12),
  disk("B", "data2", "data", 2e12, 4e12),
  disk("U", "backup-usb", "backup", 2.6e12, 5e12),
];
const map: StorageMap = {
  disks: [
    mapDisk("S", "system", "system", 1e12, 0.6e12),
    mapDisk("A", "data1", "data", 8e12, 1e12),
    mapDisk("B", "data2", "data", 4e12, 2e12),
    mapDisk("U", "backup-usb", "backup", 5e12, 2.4e12),
  ],
  summary: { sentence: "", worst: "covered" },
};

vi.mock("@/lib/useStorageMap", () => ({ useStorageMap: () => ({ map }) }));

beforeEach(() => {
  useDisksStore.setState({
    load: () => Promise.resolve(),
    list: { disks, summary: { used: 0, size: 0, disks: 4, new: 0 } } as never,
  });
});

describe("the example box storage totals", () => {
  it("are one number on the Overview tile and the Storage hero", () => {
    const { container, unmount } = render(
      <StatTiles
        sample={null}
        summary={null}
        storage={
          {
            total: { size: 12e12, used: 7.4e12, free: 4.6e12 },
            fullInDays: null,
            fullInMonths: null,
            growthPerDay: 1,
          } as never
        }
        cpuHour={[]}
        netHour={[]}
      />,
    );
    const tile = (container.textContent ?? "").replace(/\s/g, "");
    unmount();
    render(
      <ServerHero
        disks={disks}
        map={map}
        backups={null}
        selected={null}
        onSelect={() => undefined}
        onSetup={() => undefined}
        checkedAt=""
      />,
    );
    const hero = (screen.getByTestId("server-hero").textContent ?? "").replace(
      /\s/g,
      "",
    );
    // 18 TB in all, 12 TB used: never the summary API's own 12 TB / 7.4 TB.
    for (const text of ["18TB", "12TBused"]) expect(hero).toContain(text);
    expect(tile).toContain("18TB");
    expect(tile).toContain("12TBused");
    expect(tile).not.toContain("7.4TB");
  });
});
