"""Pictures for docs/architecture/bloem-storage-fallback.md."""
from kit import INK, LINE, MUTED, SOFT, TIERS, Svg, box, para

SOURCE = {"fill": "#F5F3FF", "stroke": "#8B5CF6", "label": "#6D28D9"}


def native_fallback_flow():
    s = Svg(
        1200,
        740,
        "Native storage fallback roots",
        "A library combines primary disk folders with native storage fallback locations backed by a storage plugin "
        "such as Infinidysk. Mirrored roots copy metadata from the primary with zero remote bytes read; substitute "
        "roots probe over bounded HTTP Range requests. While the primary is healthy, fallback copies stay hidden.",
    )
    s.header(
        "Native storage fallback roots",
        "Primary disk roots and native storage plugins (such as Infinidysk) share one library without rclone or FUSE.",
    )
    p, a, g, o, w = TIERS["platform"], TIERS["account"], TIERS["grey"], TIERS["org"], TIERS["warn"]

    # Column 1: Storage inputs
    s.text(40, 134, "1. Library roots", size=17, weight="700")
    box(
        s,
        40,
        150,
        320,
        136,
        g,
        "Primary filesystem roots",
        "Normal library paths (e.g. CephFS or NAS). Scanned and probed as usual; always shown to viewers while healthy.",
        size=13.5,
    )
    box(
        s,
        40,
        304,
        320,
        150,
        SOURCE,
        "Mirrored fallback (source_key + mirrors_prefix)",
        "Exact release copies via bloem.storage.infinidysk. Cataloged under bloem-storage:<loc>/<hash> by copying "
        "the primary's streams (probe_source=mirror, 0 bytes read).",
        size=13.5,
    )
    box(
        s,
        40,
        472,
        320,
        138,
        SOURCE,
        "Substitute fallback (source_key only)",
        "Alternate releases via bloem.storage.infinidysk. Probed once over direct HTTP Range GETs "
        "(probe_source=storage); background jobs skip them.",
        size=13.5,
    )

    # Arrows col 1 -> col 2
    s.arrow(362, 218, 418, 265)
    s.arrow(362, 379, 418, 379)
    s.arrow(362, 541, 418, 485)

    # Column 2: Catalog & hiding
    s.text(420, 134, "2. Catalog & hiding", size=17, weight="700")
    s.rect(420, 150, 340, 460, p["fill"], p["stroke"], rx=16, sw=1.8)
    s.text(590, 184, "bloem_fallback_storage_locations", size=15.5, weight="700", fill=p["label"], anchor="middle")
    para(
        s,
        440,
        212,
        "Each native fallback entry gets a location-scoped key prefix bloem-storage:<location_id>/ so SQL and Go "
        "filters tell it apart from primaries.",
        300,
        size=13.5,
    )

    box(
        s,
        440,
        302,
        300,
        122,
        a,
        "Primary healthy",
        "Fallback copies are hidden from versions, counts, badges, downloads, trickplay, markers and prefetch.",
        size=13.5,
    )
    box(
        s,
        440,
        442,
        300,
        146,
        w,
        "Primary missing or in trouble",
        "Fallback copy steps in automatically as the playable version. Reads flow over gRPC -> HTTP Range GETs "
        "straight to Infinidysk /.ids/.",
        size=13.5,
    )

    # Arrows col 2 -> col 3
    s.arrow(762, 363, 818, 280)
    s.arrow(762, 515, 818, 470)

    # Column 3: Playback delivery
    s.text(820, 134, "3. Playback & handover", size=17, weight="700")
    box(
        s,
        820,
        150,
        340,
        212,
        o,
        "Seamless viewer playback",
        "Direct Play and Transcode Nodes stream from the primary when healthy, or switch automatically to the "
        "native fallback copy during an outage and hand back once the primary passes a 64 KiB read check.",
        size=13.5,
    )
    box(
        s,
        820,
        382,
        340,
        228,
        g,
        "Silo switching & backups",
        "silo-switching prepare withdraws bloem_fallback_storage_locations and their catalog files before stock "
        "Silo runs; resume restores them. Whole-server backups preserve the tracking table alongside "
        "bloem_fallback_root_paths.",
        size=13.5,
    )

    # Footer bar
    s.rect(40, 636, 1120, 74, "#F8FAFC", "#CBD5E1", rx=12, sw=1.2)
    s.text(62, 664, "No FUSE mount on reader hosts", size=15, weight="700", fill=INK)
    para(
        s,
        62,
        688,
        "In symlink-tree mode the plugin reads local symlinks with os.Readlink() and fetches byte ranges directly "
        "from Infinidysk over HTTP; UI library edits preserve active native fallback locations automatically.",
        1076,
        size=13.5,
    )
    return s


def failover_lifecycle():
    s = Svg(
        1200,
        540,
        "Storage trouble detection, fallback and recovery",
        "Four stages: healthy storage has zero extra polling; real playback failures confirm trouble with a bounded "
        "64 KiB read; playback switches to the hidden fallback copy; a 20-second recovery loop clears trouble and "
        "hands sessions back to the primary.",
    )
    s.header(
        "Trouble detection, fallback and recovery",
        "No polling while healthy; real failures trigger fast cutover and automatic recovery.",
    )
    a, w, st, o = TIERS["account"], TIERS["warn"], TIERS["stop"], TIERS["org"]
    stages = [
        (
            a,
            "Healthy",
            "Zero extra storage checks. Primary copies serve viewers; fallback copies stay hidden and background "
            "jobs skip them.",
        ),
        (
            st,
            "Trouble detected",
            "A 3 s preflight timeout / EIO / empty root marks the folder, or 2 confirmed 64 KiB read failures "
            "within 2 min mark a file.",
        ),
        (
            w,
            "Fallback plays",
            "Playback start & replan serve the matching fallback copy (disk or native plugin). Audio, subtitles and "
            "position move with it.",
        ),
        (
            o,
            "Auto-recovery",
            "Only troubled folders are probed every 20 s. Once non-empty and passing a 64 KiB read, primaries "
            "reclaim playback automatically.",
        ),
    ]
    x0, y0, cw, ch, gap = 40, 132, 260, 260, 26
    for i, (c, title, body) in enumerate(stages):
        x = x0 + i * (cw + gap)
        s.rect(x, y0, cw, ch, c["fill"], c["stroke"], rx=14, sw=1.6)
        s.number(x + 26, y0 + 28, i + 1, c["stroke"])
        s.text(x + 18, y0 + 74, title, size=17, weight="700")
        para(s, x + 18, y0 + 104, body, cw - 34, size=13.5, gap=19)
        if i < len(stages) - 1:
            s.arrow(x + cw + 3, y0 + ch / 2, x + cw + gap - 3, y0 + ch / 2)

    # Return loop arrow from stage 4 back to stage 1
    s.path(f"M {x0 + 3 * (cw + gap) + cw / 2} {y0 + ch + 4} L {x0 + 3 * (cw + gap) + cw / 2} 436 L {x0 + cw / 2} 436 L {x0 + cw / 2} {y0 + ch + 8}", color=LINE, dash="6 4", width=1.8)
    s.text(600, 428, "Trouble cleared -> primary hides fallback copy again", size=13.5, weight="600", fill=SOFT, anchor="middle")

    s.rect(40, 462, 1120, 54, "#F8FAFC", "#CBD5E1", rx=10, sw=1.2)
    s.text(
        600,
        494,
        "Status endpoint: GET /api/bloem/v2/admin/platform/storage/status   |   Prometheus gauges: bloem_storage_* on SILO_METRICS_LISTEN",
        size=13.5,
        weight="600",
        fill=MUTED,
        anchor="middle",
    )
    return s


PICTURES = [
    ("native-fallback-flow", native_fallback_flow),
    ("failover-lifecycle", failover_lifecycle),
]
