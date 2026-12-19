"""Replay all 12 Pika read sequences. Each tuple groups paths from one call."""


def service(name):
    return f"Pika/Services/{name}.swift"


def view(name):
    return f"Pika/Views/{name}.swift"


EYEDROPPERS = service("Eyedroppers")
EXPORTER = service("Exporter")
DRAWER = view("ColorHistoryDrawer")
CONTENT = view("ContentView")
PREVIEW = view("ColorPreview")
MENU = (view("NavigationMenu"), view("NavigationMenuItems"))

# Each sequence follows the common opening diff. None means a full raw read.
PLAIN = [(EYEDROPPERS, DRAWER)]
TRACES = {
    ("git", "Low"): [PLAIN, PLAIN],
    ("baseline", "Low"): [
        [None, (EYEDROPPERS,)],
        [(EXPORTER, DRAWER, CONTENT, *MENU), (EYEDROPPERS,)],
    ],
    ("candidate", "Low"): [
        [None, (EYEDROPPERS,)],
        [None, (EYEDROPPERS, DRAWER)],
    ],
    ("git", "High"): [PLAIN, PLAIN],
    ("baseline", "High"): [
        [(EXPORTER,), (DRAWER,), (CONTENT, PREVIEW), MENU, (EYEDROPPERS,)],
        [None, (EYEDROPPERS,), (DRAWER,)],
    ],
    ("candidate", "High"): [
        [(EXPORTER, DRAWER, CONTENT, PREVIEW), (EYEDROPPERS, *MENU)],
        [(EXPORTER, DRAWER, CONTENT, PREVIEW, *MENU), (EYEDROPPERS,)],
    ],
}


def replay(commands, run, encode):
    def capture(*cmd):
        result = run(*cmd)
        return result.stdout + result.stderr

    selection = ["diff", "pr-base...pr-head"]
    for (arm, effort), trials in TRACES.items():
        diff = [*commands[arm], *selection]
        for number, reads in enumerate(trials, 1):
            outputs = [capture(*diff)]
            for paths in reads:
                if paths is None:
                    outputs.append(capture(*commands[arm], "--raw", *selection))
                else:
                    outputs.append(capture(*diff, "--", *paths))
            size = sum(len(encode(v.decode())) if encode else len(v) for v in outputs)
            print("  Pika replay", arm, effort, number, len(outputs), "calls", size)
