// DeepSeek Harness Desktop - Settings Page Controller
//
// DSH-style settings dialog: left navigation (general / about), right
// rows. Displays and edits application settings (currently: the DSH
// launch command) via the SettingsService bindings.

import "./style.css";
import { DSHService, SettingsService } from "../bindings/dsh-desktop";

const launchCommandInput = document.getElementById("launch-command-input") as HTMLInputElement;
const btnSave = document.getElementById("btn-save")! as HTMLButtonElement;
const btnReset = document.getElementById("btn-reset")! as HTMLButtonElement;
const btnOpenConfig = document.getElementById("btn-open-config")! as HTMLButtonElement;
const feedback = document.getElementById("settings-feedback")! as HTMLElement;
const aboutDshPath = document.getElementById("about-dsh-path")!;
const aboutProbeUrl = document.getElementById("about-probe-url")!;

const navItems = Array.from(document.querySelectorAll<HTMLButtonElement>(".settings-nav-item"));
const panels: Record<string, HTMLElement> = {
    general: document.getElementById("page-general")!,
    about: document.getElementById("page-about")!,
};

// formatError normalizes binding errors into a readable string.
function formatError(err: unknown): string {
    if (typeof err === "string") return err;
    if (err instanceof Error) return err.message;
    try {
        return JSON.stringify(err);
    } catch {
        return String(err);
    }
}

function showFeedback(ok: boolean, text: string) {
    feedback.hidden = false;
    feedback.dataset.state = ok ? "ok" : "error";
    feedback.textContent = text;
}

// refreshEnvInfo updates the About page info rows.
async function refreshEnvInfo() {
    try {
        const status = await DSHService.GetStatus();
        aboutDshPath.textContent = status.installed && status.executable ? status.executable : "未检测到";
        aboutProbeUrl.textContent = status.url || "-";
    } catch (err) {
        console.warn("failed to refresh status info", err);
    }
}

// Navigation switching.
function activateNav(page: string) {
    for (const item of navItems) {
        item.classList.toggle("active", item.dataset.page === page);
    }
    for (const [name, panel] of Object.entries(panels)) {
        panel.hidden = name !== page;
    }
}

for (const item of navItems) {
    item.addEventListener("click", () => activateNav(item.dataset.page || "general"));
}

async function load() {
    try {
        const settings = await SettingsService.GetSettings();
        launchCommandInput.value = settings.launchCommand || "dsh web";
    } catch (err) {
        showFeedback(false, "加载设置失败: " + formatError(err));
    }
    await refreshEnvInfo();
}

async function save() {
    btnSave.disabled = true;
    btnReset.disabled = true;
    try {
        const saved = await SettingsService.SaveSettings({ launchCommand: launchCommandInput.value });
        launchCommandInput.value = saved.launchCommand;
        showFeedback(true, "已保存，下次启动 DSH 时生效。");
        await refreshEnvInfo();
    } catch (err) {
        showFeedback(false, "保存失败: " + formatError(err));
    } finally {
        btnSave.disabled = false;
        btnReset.disabled = false;
    }
}

async function openConfigFile() {
    btnOpenConfig.disabled = true;
    try {
        await SettingsService.OpenConfigFile();
    } catch (err) {
        showFeedback(false, "无法打开配置文件: " + formatError(err));
    } finally {
        btnOpenConfig.disabled = false;
    }
}

btnSave.addEventListener("click", () => void save());
btnReset.addEventListener("click", () => {
    launchCommandInput.value = "dsh web";
    void save();
});
btnOpenConfig.addEventListener("click", () => void openConfigFile());

// Allow saving with Enter inside the input.
launchCommandInput.addEventListener("keydown", (event) => {
    if (event.key === "Enter") {
        event.preventDefault();
        void save();
    }
});

void load();
