# World border setup

The Mountaineer Craft Overworld border is **25,000 × 25,000 blocks**, centered at the community hub. It extends 12,500 blocks in each direction along X and Z. The server owner has applied this size. The commands below reproduce the setup or verify the current width.

## Apply at the hub

While standing at the intended border center at the hub **in the Overworld**, run these commands in-game with operator permissions:

```mcfunction
/worldborder center ~ ~
/worldborder set 25000
/worldborder get
```

The first command uses the executing player's current X and Z. Do not paste that relative-coordinate center command into the server console. For console use, supply the hub's actual X and Z and omit the leading `/`:

```text
execute in minecraft:overworld run worldborder center <hub-x> <hub-z>
execute in minecraft:overworld run worldborder set 25000
execute in minecraft:overworld run worldborder get
```

Replace the placeholders with numbers. The final command reports the current width. An optional `/worldborder warning distance 25` shows a warning near the border. Nether and End limits must be chosen and configured separately.

## Existing locations to review

The pre-change audit read 59 claim files, 84 Essentials player-data files containing 43 saved homes, and 19 warps. A 25,000-block border centered near the saved hub warp (approximately X 237, Z −62) excludes these known locations:

| Location                          | Approximate X, Z        |
| --------------------------------- | ----------------------- |
| Claim southwest of the main area  | −23,260, −16,040        |
| Saved home north of the main area | −9,435, 17,494          |
| `hostshop` warp and nearby claim  | 6,305,252, −16,600      |
| `boone` warp                      | 7,843,097, −3,345,124   |
| `farbase` home and nearby claim   | −29,020,302, 26,371,042 |

Exact edges depend on where the center command was executed. Review these locations with their owners before deleting terrain. Claims, homes and warps do not account for every unclaimed build or player position.

## Storage impact

The border limits future exploration but does not delete generated chunks or reclaim existing disk space. Chunk trimming is a separate destructive operation requiring a verified backup and review of builds to preserve. Setting the border does not itself authorize deleting terrain.

The player-facing explanation is in [World Border](../wiki/guides/world-border.md).

## Align random teleport with the border

EssentialsX handles random teleport through `/tpr`. The inspected `tpr.yml` has the Overworld random-teleport center at 0,0 with no explicit minimum or maximum range. Set an explicit center and range to match the hub-centered border.

Stand at the **same hub position used to center the border**, in the Overworld, and run:

```mcfunction
/settpr world center
/settpr world minrange 100
/settpr world maxrange 12000
```

This proposed range leaves 500 blocks between the maximum X/Z offset and the border. The minimum is a separate gameplay choice and can be adjusted to keep random arrivals farther from the hub. Test with `/tpr world`. These commands are documented recommendations; they have not been applied by the agent. Nether and End random-teleport locations have separate settings.

Reference: [EssentialsX command definitions](https://github.com/EssentialsX/Essentials/blob/2.x/Essentials/src/main/resources/plugin.yml).

## Trim chunks outside the border

Chunky is already installed. Before trimming, make and verify a full server backup, including the complete `world` folder and plugin data. A failed or unfinished backup is insufficient. Review and preserve or relocate the outlying builds listed above, and move players inside the border. Do not allow normal play during this maintenance.

Prepare a square selection matching the actual Overworld border:

```mcfunction
/chunky world world
/chunky shape square
/chunky worldborder
/chunky selection
```

Check that the selection shows the intended center and a radius of **12,500**, corresponding to a 25,000-block width. Importing the actual border avoids assuming that the center is 0,0. These selection commands do not delete chunks.

Only after the backup and preservation review, request trimming:

```mcfunction
/chunky trim
```

Read Chunky's confirmation carefully and confirm only if the target is the Overworld and deletion is **outside** the intended square. This deletes all selected outside chunks, including builds; claims do not exempt chunks from deletion. Do not use `/chunky start`, which generates terrain instead.

After trimming finishes, restart the server before reopening normal play. Check the hub, homes, farms and border. Map-rendering data may also need cleanup or a rerender; deleting terrain alone does not guarantee that Pl3xMap's cached tiles shrink. Nether and End trimming are separate operations.

References: [Chunky selection and trim commands](https://github.com/pop4959/Chunky/wiki/Commands), [Chunky trimming guidance](https://github.com/pop4959/Chunky/wiki/Trimming-chunks).

## Clean up Pl3xMap after trimming

After Chunky finishes trimming and the server has restarted, rebuild the Overworld's map tiles. This clears the rendered map images, not the Minecraft terrain. The web map will be empty or incomplete while rendering catches up.

```mcfunction
/pl3xmap resetmap world
/pl3xmap confirm
```

Wait for reset completion before starting the new render:

```mcfunction
/pl3xmap fullrender world
```

If Pl3xMap requests confirmation for the full render, run `/pl3xmap confirm` again. Check progress with `/pl3xmap status`, and refresh the browser map after completion. Run during a quiet period because a full render uses server resources.

Resetting the map without trimming the terrain or setting render limits can cause the outside areas to be rendered again. A world border alone does not remove existing terrain. Other dimensions have separate maps.

Reference: [Pl3xMap command reference](https://github-wiki-see.page/m/granny/Pl3xMap/wiki/Commands-and-Permissions).
