/**
 * @file addressText.ts
 * @description A share address as people read it.
 * Used by: AddressLines and the share's Connect section.
 */
/** An address as people read it: "smb://orchard.local/Time Machine", not "Time%20Machine". What gets copied stays encoded, which every Finder accepts. */
export function readable(address: string): string {
  try {
    return decodeURI(address);
  } catch {
    return address;
  }
}
