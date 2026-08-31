// Deepseek Harness Desktop - Bootstrap Controller
//
// Minimal launch screen: Deepseek whale logo with a breathing animation,
// a startup status line below it, and restart buttons that only appear
// when startup fails.

import "./style.css";
import { DSHService } from "../bindings/dsh-desktop";

const bootScreen = document.getElementById("boot-screen")!;
const bootLogo = document.getElementById("boot-logo")!;
const bootStatus = document.getElementById("boot-status")!;
const bootDetail = document.getElementById("boot-detail")! as HTMLElement;
const bootActions = document.getElementById("boot-actions")! as HTMLElement;
const btnRestart = document.getElementById("btn-restart")! as HTMLButtonElement;

type StepState = "detecting" | "launching" | "ready" | "not-installed" | "error";

function updateUIState(state: StepState, data: { error?: string; path?: string; url?: string } = {}) {
    switch (state) {
        case "detecting":
            bootLogo.classList.add("breathing");
            bootStatus.textContent = "正在检测 DSH 环境...";
            bootDetail.hidden = true;
            bootActions.hidden = true;
            break;

        case "launching":
            bootLogo.classList.add("breathing");
            bootStatus.textContent = "正在启动 DSH Web 服务...";
            bootDetail.hidden = !data.path;
            if (data.path) bootDetail.textContent = data.path;
            bootActions.hidden = true;
            break;

        case "ready":
            bootLogo.classList.add("breathing");
            bootStatus.textContent = "启动成功，正在进入 DSH 界面...";
            bootDetail.hidden = true;
            bootActions.hidden = true;
            break;

        case "not-installed":
            bootLogo.classList.remove("breathing");
            bootStatus.textContent = "未检测到 DSH";
            bootDetail.hidden = false;
            bootDetail.textContent = "请先安装 dsh 并确认可在终端中运行，然后重新检测。";
            btnRestart.textContent = "重新检测";
            bootActions.hidden = false;
            break;

        case "error":
            bootLogo.classList.remove("breathing");
            bootStatus.textContent = "DSH 启动遇到异常";
            bootDetail.hidden = !data.error;
            if (data.error) bootDetail.textContent = data.error;
            btnRestart.textContent = "重新启动";
            bootActions.hidden = false;
            break;
    }
}

// Format Go errors into a readable string.
function formatError(err: unknown): string {
    if (typeof err === "string") return err;
    if (err instanceof Error) return err.message;
    try {
        return JSON.stringify(err);
    } catch {
        return String(err);
    }
}

// Smooth fade-out once the DSH page takes over.
function triggerFadeOut() {
    bootScreen.classList.add("fade-out");
}

// Master launch workflow.
async function runLaunchWorkflow() {
    updateUIState("detecting");

    try {
        // Step 1: Detect executable & probe existing instance.
        const status = await DSHService.RefreshStatus();

        if (status.running) {
            updateUIState("ready", { url: status.url });
            setTimeout(triggerFadeOut, 300);
            return;
        }

        if (!status.installed) {
            updateUIState("not-installed");
            return;
        }

        // Step 2: DSH found, auto launch.
        updateUIState("launching", { path: status.executable });
        const result = await DSHService.StartDSH();

        if (result.success) {
            updateUIState("ready", { url: result.url });
            setTimeout(triggerFadeOut, 300);
        } else {
            updateUIState("error", { error: result.error || "服务启动超时或退出" });
        }
    } catch (err) {
        updateUIState("error", { error: formatError(err) });
    }
}

btnRestart.addEventListener("click", () => void runLaunchWorkflow());

// Run immediately upon window creation.
void runLaunchWorkflow();
