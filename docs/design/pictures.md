# Pictures

Yard's pictures are small clay scenes of a container yard that sum up the box and decorate its screens. They are drawn on Frameer's clay kit. Code: `frontend/src/pictures/`.

## The rules

1. **Words carry status.** Every state, count and label is DOM text beside the picture. No text is drawn in a canvas, except on keycaps. Every problem the yard shows is also in the attention strip.
2. **Pictures are decorative.** The Overview yard and an app's bay are `role="img"` with a generated `aria-label`. Every other picture is `aria-hidden`.
3. **Still.** A picture moves only for something that happens: a deploy, an update, a restart, a backup, freed space, a certificate renewal, lights coming on. Every motion ends. A state that lasts plays for 6 s and then rests; a crane holds a restarting app for at most 60 s.
4. **Steps.** Pictures read quantised numbers (`kit/steps.ts`), with hysteresis, so a new sample repaints nothing unless a step changed.
5. **Colours.** Greys come from `--clay-0..8`, hues from `--hue-<name>-fill/-stroke`, light from `pal.warm`. The only literal colours are white and black as `mix()` targets and the night tints in `dusk`. Lights are green (fine), orange (needs a look) and red (failed). Work in progress is warm white, so pictures use exactly three status colours. Outside the deploy and update pictures, lights show only what needs a person.
6. **Coral** is inside a picture only on Drift's container, pulled toward the greys. Chrome around a picture uses coral only for actions, the current item and selection.
7. **Reduced motion.** Every draw shows the finished state and returns `false`.
8. **Dark mode.** Pictures repaint on the `html.dark` class. Floodlights are on in dark mode and from 17:00.
9. **Phone.** Frameer's `fitBox` projects a scene into its box, so nothing is cut at 375 px. Heights are fixed per place, so the layout does not jump when a picture arrives.
10. **Lazy.** Every canvas loads through `lazyPicture` from its own folder. `PictureBox` takes its full size first.
11. **No setting.** There is no switch to turn pictures off.
12. Yard never wakes a sleeping disk to draw it.

## Where they are

Scenes are folders in `frontend/src/pictures/`.

| Picture | Where | Scene | Desktop size | Phone |
|---|---|---|---|---|
| The container yard | Overview | `yard` | full width x 280 | x 220, behind the attention list |
| An app's bay | App page | `bay` | full width x 190 | x 150 |
| Built in place | Deploy progress | `build` | full width x 170 | x 140 |
| The swap | Update card and job view | `swap` | full width x 170 | x 140 |
| Waiting at the gate | Updates page; the van at the Overview gate | `gate` | x 150 | x 120 |
| Jars | Storage > Disks, Overview's Disks card | `jars` (SVG) | 72 wide; Overview 40 | same |
| Three places, the trip, layers | Backups page head, a backup's panel, Overview's Backups card | `backups` | x 170, x 150, 200 x 150; Overview x 64 | x 140, x 120 |
| Rings of reach, ways in, the public gate | Network > Routes and From the internet, Overview's "Reaching your apps" | `network` | x 200; 72 x 56 | x 160 |
| Mailboxes | People | `people` | 92 x 110 each | same, wraps |
| The yard builds | First-run guide | `firstrun` | card width x 180 | x 140 |
| Empty states | Frameer's `EmptyState` | `empty` | 168 x 120, 128 x 92, 88 x 64 | same |
| The morning after, the year | Overview's top cards | `morning`, `year` | 160 x 120; full width x 220 | 120 x 90; x 180 |
| A parcel, keycaps, a container off its bay | After a Yard update, the shortcuts sheet, the error screen | `moments` | 160 x 120, 180 x 96, 168 x 120 | same |
| Freed space | Docker clean-up result | `cleanup` | dialog width x 120 | same |
| Sign-in add-ons | Sign-in page | `signin` | 52 to 92 px each | hidden |
| Loading | Start screen and Overview's first read | `loading` | 160 x 120 | same |

## What they show

- **The yard** shows up to six bays: the app the crane works on, then apps that need a person, then pinned apps, then by name. The label counts the rest. A cloud stands over each thing that needs you (at most three, worst first), with rain for a failure. It grows one tree per full 30 days of uptime, at most five.
- **Working** means an app deploying, updating or removing, a backup running or a host job. The mark and the crane share `performance.now() % 2200`.
- **A power cut** shows while the box is out of reach during a restart. `waking` lasts 15 minutes after boot.
- **The swap** plays backwards during a rollback. After a failed update reaches the restart step, the light stays red until History confirms the rollback for that job. Only then does it turn green.
- **Rings of reach:** Yard's server on a green disc with a puck per route (at most 10), and around it the internet ring with a puck per public route (at most 8). The ring is grey when nothing is public.
- **Ways in:** a cottage for home, a tunnel through a hill for the tailnet, a road with a boom gate for the internet. A way that is off is grey as a whole.
- **Certificates:** the gate light is red for a public route without a certificate and orange within 14 days of expiry. It flashes once when a certificate is newer than this browser last saw.
- **A backup place** is green up to 36 hours since its last good copy, orange up to 7 days, and red after that or after a failed run.
- **The jar** fills in the level colour: coral, orange from 80% used, red over 90%. Its lid is dark while the disk sleeps. Temperature is a reading, not a colour.
- **A mailbox** has its flag up when the person's home folder changed today.
- **The morning card** shows once a day between 05:00 and 14:00, with up to five things that happened between 22:00 and 07:00.
- **The year card** shows from 24 December to 1 January until dismissed, and on `?year=1`.
- **The parcel** shows after a successful update of Yard, until opened.
- **Settings pages** have no picture. Their headers use the settings kit's neutral line icon.

## The shared kit

`frontend/src/pictures/kit/` sits on Frameer's clay kit (`@frameer/clay/*`) and its picture helpers. Yard never copies a Frameer module.

| File | What it holds |
|---|---|
| `ClayPicture.tsx` | The canvas wrapper |
| `palette.ts` | Greys, hues, coral and light, read from tokens |
| `container.ts`, `pieces.ts`, `things.ts`, `machines.ts` | The container, lamp, fence, bay, server, crane, van, mailbox, jar |
| `lights.ts`, `motion.ts`, `steps.ts` | Floodlights, beats and durations, quantising |
| `model.ts` | One bay model shared by the yard and the bay picture |

Each scene folder has the same shape: a pure `model.ts` (data in, quantised model out), `draw*.ts` (a function of the frame and the model), a lazily loaded `*Canvas.tsx`, and an `index.tsx` that exports the picture and its label. Scenes share kit pieces and never import each other's drawing. Render code takes the time from `lib/useNow.ts` and does not call `Date.now()`.

## Tests

- Models are tested with plain inputs.
- Draws run against a fake 2D context (`kit/test/fakeContext.ts`). They assert what is drawn, not pixels. There are no pixel snapshots.
- Components assert the words beside each picture and its `aria` role.
