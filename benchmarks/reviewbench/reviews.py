"""Replay 30 reviews on four public PRs, including full and targeted rereads."""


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
PIKA = {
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


CLIENT = ("packages/pg/lib/client.js", "packages/pg/lib/diagnostics.js")
POSTGRES = {
    ("git", "Low"): [[]],
    ("baseline", "Low"): [[CLIENT]],
    ("candidate", "Low"): [[None]],
    ("git", "High"): [[]],
    ("baseline", "High"): [[CLIENT]],
    ("candidate", "High"): [[CLIENT]],
}

MAIN = "src/main/java/seedu/address/"
TEST = "src/test/java/seedu/address/"
STORE = MAIN + "storage/JsonSerializableAddressBook.java"
LOGIC = MAIN + "logic/LogicManager.java"
PANEL = MAIN + "ui/PlannerListPanel.java"
PLANNER = (MAIN + "model/ModelManager.java", STORE, PANEL, MAIN + "ui/MainWindow.java",
           TEST + "logic/LogicManagerTest.java")
NOTE = (LOGIC, MAIN + "logic/commands/NoteCommand.java", TEST + "logic/commands/NoteCommandTest.java",
        TEST + "model/ModelManagerTest.java", TEST + "storage/JsonSerializableAddressBookTest.java")
ADDRESS_BOOK = {
    ("git", "Low"): [[]],
    ("baseline", "Low"): [[None]],
    ("candidate", "Low"): [[PLANNER]],
    ("git", "High"): [[(STORE, LOGIC, PANEL)]],
    ("baseline", "High"): [[None, ("--raw", STORE, PANEL, LOGIC)]],
    ("candidate", "High"): [[PLANNER, NOTE]],
}

FASTIMAGE = {
    (arm, effort): [[]] if arm == "git" else [[None]]
    for arm in ("git", "baseline", "candidate") for effort in ("Low", "High")
}

TRACES = {
    "brianc/node-postgres#3650": POSTGRES,
    "AY2526S2-CS2103T-W14-3/tp#152": ADDRESS_BOOK,
    "superhighfives/pika#200": PIKA,
    "sdsykes/fastimage#165": FASTIMAGE,
}


def replay(label, commands, run, encode):
    def capture(*cmd):
        result = run(*cmd)
        return result.stdout + result.stderr

    selection = ["diff", "pr-base...pr-head"]
    for (arm, effort), trials in TRACES[label].items():
        diff = [*commands[arm], *selection]
        for number, reads in enumerate(trials, 1):
            outputs = [capture(*diff)]
            for paths in reads:
                if paths is None:
                    outputs.append(capture(*commands[arm], "--raw", *selection))
                elif paths[0] == "--raw":
                    outputs.append(capture(*commands[arm], "--raw", *selection, "--", *paths[1:]))
                else:
                    outputs.append(capture(*diff, "--", *paths))
            size = sum(len(encode(v.decode())) if encode else len(v) for v in outputs)
            print("  replay", label, arm, effort, number, len(outputs), "calls", size)
