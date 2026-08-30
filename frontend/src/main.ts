// DeepSeek Harness Desktop - Main Bootstrap Controller
//
// Provides automatic launch, interactive cyber terminal output,
// rich error diagnosis and smooth fade-out transition to the DSH Web UI.

import "./style.css";
import { DSHService } from "../bindings/dsh-desktop";

// Layout & Animation
const appLayout = document.getElementById("app-layout")!;
const headerStatusDot = document.getElementById("header-status-dot")!;
const headerStatusText = document.getElementById("header-status-text")!;

// Hero Left Components
const statusTitle = document.getElementById("status-title")!;
const statusDetail = document.getElementById("status-detail")!;
const progressContainer = document.getElementById("progress-container")! as HTMLElement;
const detectedPathBadge = document.getElementById("detected-path-badge")! as HTMLElement;
const detectedPathText = document.getElementById("detected-path-text")!;
const actionsGroup = document.getElementById("actions-group")! as HTMLElement;
const btnStart = document.getElementById("btn-start")! as HTMLButtonElement;
const btnRetry = document.getElementById("btn-retry")! as HTMLButtonElement;

// Cyber Terminal Components
const tLine1 = document.getElementById("t-line-1")!;
const tLine2 = document.getElementById("t-line-2")!;
const tLiveMsg = document.getElementById("t-live-msg")!;
const terminalErrorBlock = document.getElementById("terminal-error-block")! as HTMLElement;
const errorTitle = document.getElementById("error-title")!;
const errorLog = document.getElementById("error-log")!;

type StepState = "detecting" | "launching" | "ready" | "not-installed" | "error";

function updateUIState(state: StepState, data: { msg?: string; error?: string; path?: string; url?: string } = {}) {
    switch (state) {
        case "detecting":
            headerStatusDot.dataset.state = "active";
            headerStatusText.textContent = "环境检测中";
            statusTitle.textContent = "正在探测 DSH 运行时...";
            statusDetail.textContent = "检查 Node.js 环境与 dsh 可执行文件路径...";
            progressContainer.hidden = false;
            actionsGroup.hidden = true;
            terminalErrorBlock.hidden = true;
            tLine1.innerHTML = `<span class="t-prefix">ℹ</span> 正在探测系统 Node.js 与 DSH 环境...`;
            tLiveMsg.textContent = "正在执行路径嗅探与状态自检...";
            break;

        case "launching":
            headerStatusDot.dataset.state = "active";
            headerStatusText.textContent = "服务拉起中";
            statusTitle.textContent = "正在启动 DSH Web 服务...";
            statusDetail.textContent = "拉起后台守护服务并等待端口监听 (127.0.0.1:3080)...";
            if (data.path) {
                detectedPathText.textContent = data.path;
                detectedPathBadge.hidden = false;
            }
            progressContainer.hidden = false;
            actionsGroup.hidden = true;
            terminalErrorBlock.hidden = true;
            tLine1.innerHTML = `<span class="t-prefix" style="color:#34d399">✔</span> 找到 DSH: <span style="color:#93c5fd">${data.path || "dsh"}</span>`;
            tLine2.innerHTML = `<span class="t-prefix">⚡</span> 正在启动后台进程: <span style="color:#ffffff">dsh web --port 3080</span>`;
            tLiveMsg.textContent = "轮询等待 HTTP 端口 (127.0.0.1:3080) 响应...";
            break;

        case "ready":
            headerStatusDot.dataset.state = "ok";
            headerStatusText.textContent = "运行时就绪";
            statusTitle.textContent = "DSH Web 启动成功！";
            statusDetail.textContent = "服务握手就绪，正在无缝加载 Web 界面...";
            progressContainer.hidden = false;
            actionsGroup.hidden = true;
            terminalErrorBlock.hidden = true;
            tLiveMsg.innerHTML = `<span style="color:#34d399">✔ HTTP 端点就绪 (${data.url || "http://127.0.0.1:3080"})，正在切入界面...</span>`;
            break;

        case "not-installed":
            headerStatusDot.dataset.state = "error";
            headerStatusText.textContent = "未检测到环境";
            statusTitle.textContent = "未检测到 DSH 环境";
            statusDetail.textContent = "系统中未找到 dsh。请安装后在终端确认可运行，或点击重新检测。";
            detectedPathBadge.hidden = true;
            progressContainer.hidden = true;
            actionsGroup.hidden = false;
            btnStart.hidden = true;
            btnRetry.hidden = false;

            terminalErrorBlock.hidden = false;
            errorTitle.textContent = "DSH Command Not Found";
            errorLog.textContent = `# 请在终端中执行全局安装:\n$ npm install -g @deepseek-ai/dsh\n\n# 或者使用 npx 直接启动:\n$ npx @deepseek-ai/dsh web`;
            tLiveMsg.textContent = "等待用户配置或安装 DSH 运行环境...";
            break;

        case "error":
            headerStatusDot.dataset.state = "error";
            headerStatusText.textContent = "启动异常";
            statusTitle.textContent = "DSH 启动遇到异常";
            statusDetail.textContent = "无法建立与 DSH Web 服务的连接，请检查下方终端日志。";
            progressContainer.hidden = true;
            actionsGroup.hidden = false;
            btnStart.hidden = false;
            btnRetry.hidden = false;

            terminalErrorBlock.hidden = false;
            errorTitle.textContent = "Service Startup Failed";
            errorLog.textContent = data.error || "未知错误，请重试";
            tLiveMsg.textContent = "启动未完成，详见下方日志。若进程仍在后台启动，就绪后将自动进入界面。";
            break;
    }
}

// Format Go error.
function formatError(err: unknown): string {
    if (typeof err === "string") return err;
    if (err instanceof Error) return err.message;
    try {
        return JSON.stringify(err);
    } catch {
        return String(err);
    }
}

// Smooth transition helper.
function triggerSmoothTransition() {
    appLayout.classList.add("fade-out");
}

// Master Launch Workflow
async function runLaunchWorkflow() {
    updateUIState("detecting");
    
    try {
        // Step 1: Detect executable & probe existing instance.
        const status = await DSHService.RefreshStatus();

        if (status.running) {
            updateUIState("ready", { url: status.url });
            setTimeout(triggerSmoothTransition, 300);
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
            setTimeout(triggerSmoothTransition, 300);
        } else {
            updateUIState("error", { error: result.error || "服务启动超时或退出" });
        }
    } catch (err) {
        updateUIState("error", { error: formatError(err) });
    }
}

// Event Listeners
btnStart.addEventListener("click", () => void runLaunchWorkflow());
btnRetry.addEventListener("click", () => void runLaunchWorkflow());

// Run immediately upon window creation.
void runLaunchWorkflow();
