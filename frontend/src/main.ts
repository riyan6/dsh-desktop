// DSH Desktop bootstrap page.
//
// This page is only shown while DSH web is not running. It reads the status
// from the Go service, renders it, and triggers StartDSH / RefreshStatus.
// All detection, probing and process management happens in Go; the frontend
// only renders state and forwards button clicks.
import { DSHService } from "../bindings/dsh-desktop";

// UI element references.
const statusIcon = document.getElementById("status-icon")!;
const statusTitle = document.getElementById("status-title")!;
const statusDetail = document.getElementById("status-detail")!;
const errorArea = document.getElementById("error-area")! as HTMLElement;
const errorText = document.getElementById("error-text")! as HTMLElement;
const btnStart = document.getElementById("btn-start")! as HTMLButtonElement;
const btnRetry = document.getElementById("btn-retry")! as HTMLButtonElement;
const startLabel = document.getElementById("start-label")!;
const startSpinner = document.getElementById("start-spinner")! as HTMLElement;

type FrontendState =
    | "loading"
    | "not-installed"
    | "stopped"
    | "starting"
    | "running"
    | "error";

let currentState: FrontendState = "loading";

function setState(state: FrontendState, detail = "", error = "") {
    currentState = state;

    // Icon state.
    statusIcon.dataset.state = state;

    // Title + detail.
    switch (state) {
        case "loading":
            statusTitle.textContent = "正在检查 DSH...";
            statusDetail.textContent = "";
            break;
        case "not-installed":
            statusTitle.textContent = "未检测到 DSH";
            statusDetail.textContent =
                "没有在当前电脑上找到 dsh 可执行文件。\n请先安装 DSH，并确认终端能够运行 dsh。";
            break;
        case "stopped":
            statusTitle.textContent = "DSH Web 尚未运行";
            statusDetail.textContent = detail || "检测到 dsh 已安装。";
            break;
        case "starting":
            statusTitle.textContent = "正在启动 DSH Web...";
            statusDetail.textContent = detail;
            break;
        case "running":
            statusTitle.textContent = "DSH Web 正在运行";
            statusDetail.textContent = detail;
            break;
        case "error":
            statusTitle.textContent = "启动失败";
            statusDetail.textContent = "";
            break;
    }

    // Error area.
    if (error) {
        errorText.textContent = error;
        errorArea.hidden = false;
    } else {
        errorArea.hidden = true;
        errorText.textContent = "";
    }

    // Buttons.
    const showStart = state === "stopped";
    const showRetry = state === "not-installed" || state === "error" || state === "stopped";
    const starting = state === "starting";

    btnStart.hidden = !showStart;
    btnRetry.hidden = !showRetry;
    btnStart.disabled = starting;
    btnRetry.disabled = starting;
    startSpinner.hidden = !starting;
    startLabel.textContent = starting ? "正在启动..." : "启动 DSH";
}

// Format a Go error message for display, trimming the error prefix noise.
function formatError(err: unknown): string {
    if (typeof err === "string") return err;
    if (err instanceof Error) return err.message;
    try {
        return JSON.stringify(err);
    } catch {
        return String(err);
    }
}

// Render the status from the Go service.
function renderStatus(status: {
    installed: boolean;
    running: boolean;
    starting: boolean;
    executable: string;
    url: string;
}) {
    if (status.running) {
        setState("running", `DSH 已就绪：${status.url || "http://127.0.0.1:3080/"}`);
        return;
    }
    if (status.starting) {
        setState("starting", "正在等待 Web 服务就绪...");
        return;
    }
    if (!status.installed) {
        setState("not-installed");
        return;
    }
    setState("stopped", status.executable || "检测到 dsh 已安装。");
}

// Fetch the current status and render it.
async function refresh() {
    setState("loading");
    try {
        const status = await DSHService.GetStatus();
        renderStatus(status);
    } catch (err) {
        setState("error", "", formatError(err));
    }
}

// Start DSH via the Go service.
async function startDSH() {
    setState("starting", "正在等待 Web 服务就绪...");
    try {
        const result = await DSHService.StartDSH();
        if (result.success) {
            setState("running", `DSH 已就绪：${result.url}`);
        } else {
            setState("error", "", result.error || "启动 DSH 失败");
        }
    } catch (err) {
        setState("error", "", formatError(err));
    }
}

// Re-run detection (RefreshStatus) and render.
async function retry() {
    setState("loading");
    try {
        const status = await DSHService.RefreshStatus();
        renderStatus(status);
    } catch (err) {
        setState("error", "", formatError(err));
    }
}

btnStart.addEventListener("click", () => void startDSH());
btnRetry.addEventListener("click", () => void retry());

// Initial load.
void refresh();

// Keep the UI current: poll the status every few seconds so that if the
// user starts dsh web externally the app notices and (via Go) navigates.
window.setInterval(() => {
    if (currentState === "starting") return; // StartDSH is authoritative.
    void refresh();
}, 5000);
