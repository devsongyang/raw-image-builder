import { useEffect, useMemo, useRef, useState } from "react";
import {
  createRun,
  fetchDefaults,
  fetchHealth,
  fetchLog,
  fetchProfiles,
  getRun,
  listRuns,
  postAction,
  screenshotURL,
} from "./api";
import type { Params, Profile, RunState } from "./types";

const STEP_TITLES = [
  "Profile 与参数",
  "主机预检",
  "下载 / SHA256 / raw",
  "chroot 定制",
  "清零与 QEMU SeaBIOS",
  "结果与 Glance 命令",
];

function emptyParams(): Params {
  return {
    profileId: "ubuntu-24.04",
    imageURL: "",
    checksumURL: "",
    localImagePath: "",
    imageName: "",
    description: "",
    caCertRoot: "",
    caCertCloud: "",
    dnsServers: ["192.0.2.10", "192.0.2.11"],
    welcomeBanner: "Welcome to Example Cloud Elastic Compute Service !",
    motdStyle: "append",
    allowRootPasswordLogin: true,
    glanceProject: "images",
    minDisk: 10,
    minRam: 1024,
    cpuTrait: "",
    openEulerVariant: "40g",
    dryRun: true,
    pauseBetweenSteps: false,
  };
}

function formatBytes(n?: number): string {
  if (!n) return "-";
  if (n >= 1024 ** 3) return `${(n / 1024 ** 3).toFixed(2)} GiB`;
  if (n >= 1024 ** 2) return `${(n / 1024 ** 2).toFixed(2)} MiB`;
  return `${n} B`;
}

async function copyText(text: string) {
  await navigator.clipboard.writeText(text);
}

export default function App() {
  const [profiles, setProfiles] = useState<Profile[]>([]);
  const [params, setParams] = useState<Params>(emptyParams());
  const [run, setRun] = useState<RunState | null>(null);
  const [history, setHistory] = useState<RunState[]>([]);
  const [logs, setLogs] = useState<Record<number, string>>({});
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [viewStep, setViewStep] = useState(1);
  const logRef = useRef<HTMLPreElement>(null);

  const profile = useMemo(
    () => profiles.find((p) => p.id === params.profileId) || profiles[0],
    [profiles, params.profileId]
  );

  useEffect(() => {
    (async () => {
      try {
        const [plist, health] = await Promise.all([fetchProfiles(), fetchHealth()]);
        setProfiles(plist);
        const def = plist.find((p) => p.default) || plist[0];
        const d = await fetchDefaults(def.id);
        d.dryRun = health.dryRunDefault || d.dryRun;
        setParams({ ...emptyParams(), ...d, localImagePath: d.localImagePath || "" });
        setHistory((await listRuns()) || []);
      } catch (e) {
        setError(String(e));
      }
    })();
  }, []);

  useEffect(() => {
    if (!run) return;
    const es = new EventSource(`/api/runs/${run.id}/events`);
    es.onmessage = (ev) => {
      try {
        const data = JSON.parse(ev.data) as { type: string; step?: number; line?: string; state?: RunState };
        if (data.state) {
          setRun(data.state);
          setViewStep(data.state.currentStep || 1);
        }
        if (data.type === "log" && data.step && data.line) {
          setLogs((prev) => ({ ...prev, [data.step!]: `${prev[data.step!] || ""}${data.line}\n` }));
        }
      } catch {
        /* ignore malformed events */
      }
    };
    const timer = window.setInterval(async () => {
      try {
        const latest = await getRun(run.id);
        setRun(latest);
        const nextLogs: Record<number, string> = {};
        for (let i = 2; i <= 6; i++) {
          nextLogs[i] = await fetchLog(run.id, i);
        }
        setLogs(nextLogs);
        if (latest.status === "succeeded" || latest.status === "failed" || latest.status === "cancelled") {
          setHistory((await listRuns()) || []);
        }
      } catch {
        /* keep last known state */
      }
    }, 800);
    return () => {
      es.close();
      window.clearInterval(timer);
    };
  }, [run?.id]);

  useEffect(() => {
    if (logRef.current) {
      logRef.current.scrollTop = logRef.current.scrollHeight;
    }
  }, [logs, viewStep]);

  async function onProfileChange(id: string) {
    const d = await fetchDefaults(id);
    setParams((prev) => ({
      ...prev,
      ...d,
      dryRun: prev.dryRun,
      pauseBetweenSteps: prev.pauseBetweenSteps,
      localImagePath: "",
    }));
  }

  async function startBuild() {
    setBusy(true);
    setError("");
    try {
      const created = await createRun(params);
      setLogs({});
      setRun(created);
      setViewStep(2);
      await postAction(created.id, "start");
      setHistory((await listRuns()) || []);
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  }

  async function act(action: "next" | "retry" | "cancel") {
    if (!run) return;
    setBusy(true);
    setError("");
    try {
      await postAction(run.id, action);
      setRun(await getRun(run.id));
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  }

  async function openHistory(id: string) {
    const st = await getRun(id);
    setRun(st);
    setParams(st.params);
    setViewStep(st.currentStep || 1);
    const nextLogs: Record<number, string> = {};
    for (let i = 2; i <= 6; i++) {
      nextLogs[i] = await fetchLog(id, i);
    }
    setLogs(nextLogs);
  }

  const currentLog = logs[viewStep] || "";
  const canNext = run && (run.status === "paused" || run.status === "idle") && run.currentStep < 6;
  const canRetry = run && run.status === "failed";
  const canCancel = run && (run.status === "running" || run.status === "paused");

  return (
    <div className="app">
      <header className="top">
        <div>
          <h1>OpenStack 镜像构建向导</h1>
          <p>在镜像构建主机上制作并本地验证 raw 镜像。Glance 上传命令仅生成，不自动执行。</p>
        </div>
        <div className="badge">{params.dryRun ? "Dry-Run / Simulation Mode" : "真实构建模式"}</div>
      </header>

      <div className="layout">
        <aside className="steps">
          {STEP_TITLES.map((title, idx) => {
            const n = idx + 1;
            const st = run?.steps?.[idx]?.status || (n === 1 ? "done" : "pending");
            return (
              <button
                key={n}
                className={`step ${viewStep === n ? "active" : ""} ${st}`}
                onClick={() => setViewStep(n)}
              >
                <span className="num">{n}</span>
                <span>
                  <strong>{title}</strong>
                  <small>{st}</small>
                </span>
              </button>
            );
          })}
          <div className="history">
            <h3>历史运行</h3>
            {history.length === 0 && <p className="muted">暂无记录</p>}
            {history.map((h) => (
              <button key={h.id} className="hist" onClick={() => openHistory(h.id)}>
                <span>{h.params.profileId}</span>
                <small>
                  {h.status} · {h.id}
                </small>
              </button>
            ))}
          </div>
        </aside>

        <main className="panel">
          {error && <div className="error">{error}</div>}
          {run?.error && <div className="error">{run.error}</div>}

          {viewStep === 1 && (
            <section>
              <h2>步骤 1 — Profile 与参数配置</h2>
              <div className="grid">
                <label>
                  OS Profile
                  <select value={params.profileId} onChange={(e) => onProfileChange(e.target.value)}>
                    {profiles.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.displayName}
                        {p.default ? "（默认）" : ""}
                      </option>
                    ))}
                  </select>
                </label>
                {params.profileId === "openeuler-24.03-lts-sp4" && (
                  <label>
                    openEuler 规格
                    <select
                      value={params.openEulerVariant}
                      onChange={(e) =>
                        setParams({
                          ...params,
                          openEulerVariant: e.target.value,
                          minDisk: e.target.value === "8g" ? 10 : 40,
                        })
                      }
                    >
                      <option value="40g">40 GiB 标准版</option>
                      <option value="8g">8 GiB 缩小版</option>
                    </select>
                  </label>
                )}
                <label className="wide">
                  上游镜像 URL
                  <input value={params.imageURL} onChange={(e) => setParams({ ...params, imageURL: e.target.value })} />
                </label>
                <label className="wide">
                  SHA256SUMS URL
                  <input
                    value={params.checksumURL}
                    onChange={(e) => setParams({ ...params, checksumURL: e.target.value })}
                  />
                </label>
                <label className="wide">
                  本地已下载镜像路径（可选）
                  <input
                    value={params.localImagePath}
                    onChange={(e) => setParams({ ...params, localImagePath: e.target.value })}
                    placeholder="/root/image-build/upstream/..."
                  />
                </label>
                <label>
                  目标镜像名称
                  <input value={params.imageName} onChange={(e) => setParams({ ...params, imageName: e.target.value })} />
                </label>
                <label>
                  描述
                  <input
                    value={params.description}
                    onChange={(e) => setParams({ ...params, description: e.target.value })}
                  />
                </label>
                <label>
                  OrgRootCA.crt
                  <input value={params.caCertRoot} onChange={(e) => setParams({ ...params, caCertRoot: e.target.value })} />
                </label>
                <label>
                  CloudCA.crt
                  <input
                    value={params.caCertCloud}
                    onChange={(e) => setParams({ ...params, caCertCloud: e.target.value })}
                  />
                </label>
                <label>
                  构建期临时 DNS
                  <input
                    value={params.dnsServers.join(",")}
                    onChange={(e) =>
                      setParams({
                        ...params,
                        dnsServers: e.target.value.split(",").map((s) => s.trim()).filter(Boolean),
                      })
                    }
                  />
                </label>
                <label>
                  MOTD 风格
                  <select value={params.motdStyle} onChange={(e) => setParams({ ...params, motdStyle: e.target.value })}>
                    <option value="append">保留系统默认 MOTD，末尾追加欢迎语</option>
                    <option value="banner-only">仅显示自定义欢迎语</option>
                  </select>
                </label>
                <label className="wide">
                  欢迎语
                  <input
                    value={params.welcomeBanner}
                    onChange={(e) => setParams({ ...params, welcomeBanner: e.target.value })}
                  />
                </label>
                <label>
                  Glance project
                  <input
                    value={params.glanceProject}
                    onChange={(e) => setParams({ ...params, glanceProject: e.target.value })}
                  />
                </label>
                <label>
                  min-disk
                  <input
                    type="number"
                    value={params.minDisk}
                    onChange={(e) => setParams({ ...params, minDisk: Number(e.target.value) })}
                  />
                </label>
                <label>
                  min-ram
                  <input
                    type="number"
                    value={params.minRam}
                    onChange={(e) => setParams({ ...params, minRam: Number(e.target.value) })}
                  />
                </label>
                <label className="wide">
                  optional CPU trait（可选）
                  <input
                    value={params.cpuTrait}
                    onChange={(e) => setParams({ ...params, cpuTrait: e.target.value })}
                    placeholder="trait:CUSTOM_CPU_XEON_6226R=required"
                  />
                </label>
              </div>
              <div className="toggles">
                <label>
                  <input
                    type="checkbox"
                    checked={params.allowRootPasswordLogin}
                    onChange={(e) => setParams({ ...params, allowRootPasswordLogin: e.target.checked })}
                  />
                  允许 root 密码登录（镜像中不预置密码）
                </label>
                <label>
                  <input
                    type="checkbox"
                    checked={params.dryRun}
                    onChange={(e) => setParams({ ...params, dryRun: e.target.checked })}
                  />
                  Dry-Run / Simulation Mode
                </label>
                <label>
                  <input
                    type="checkbox"
                    checked={params.pauseBetweenSteps}
                    onChange={(e) => setParams({ ...params, pauseBetweenSteps: e.target.checked })}
                  />
                  步骤之间暂停
                </label>
              </div>
              {profile?.notes && (
                <ul className="notes">
                  {profile.notes.map((n) => (
                    <li key={n}>{n}</li>
                  ))}
                </ul>
              )}
              <div className="actions">
                <button className="primary" disabled={busy} onClick={startBuild}>
                  开始构建
                </button>
              </div>
            </section>
          )}

          {viewStep === 2 && (
            <section>
              <h2>步骤 2 — 主机预检</h2>
              <p>检查 qemu-img、qemu-nbd、guestfish、磁盘空间、/dev/nbd*、CA 文件与构建锁。</p>
              <table>
                <thead>
                  <tr>
                    <th>检查项</th>
                    <th>结果</th>
                    <th>详情</th>
                  </tr>
                </thead>
                <tbody>
                  {(run?.preflight || []).map((c) => (
                    <tr key={c.name}>
                      <td>{c.name}</td>
                      <td>{c.skipped ? "SKIP" : c.ok ? "PASS" : "FAIL"}</td>
                      <td>{c.detail}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </section>
          )}

          {viewStep === 3 && (
            <section>
              <h2>步骤 3 — 下载、SHA256 校验与 raw 转换</h2>
              <p>
                Ubuntu 24.04 严禁 virt-resize 与 10 GiB padding，必须保持 GPT p14 / p15 / p16 / p1。Ubuntu 26.04 扩展 +2
                GiB。Rocky 10.3 为 GPT 4 分区 xfs。openEuler 为 MBR。
              </p>
              <dl className="facts">
                <div>
                  <dt>raw 路径</dt>
                  <dd>{run?.artifact.rawPath || "-"}</dd>
                </div>
                <div>
                  <dt>virtual size</dt>
                  <dd>{formatBytes(run?.artifact.virtualSize)}</dd>
                </div>
              </dl>
            </section>
          )}

          {viewStep === 4 && (
            <section>
              <h2>步骤 4 — chroot 定制</h2>
              <p>
                通过空闲 /dev/nbdX 挂载分区，bind-mount /dev、/proc、/sys、/run。安装 CA、官方软件源、三处欢迎
                banner、qemu-guest-agent、cloud-init，并执行 cloud-init clean。Rocky 在 chroot 后执行 SELinux
                relabel。openEuler 绑定消毒后的 guest /proc/cmdline，并重建非 host-only 的 dracut initramfs。
              </p>
            </section>
          )}

          {viewStep === 5 && (
            <section>
              <h2>步骤 5 — 收缩/清零与本地 QEMU SeaBIOS 验证</h2>
              <p>ext4 使用 zerofree，xfs 使用 fstrim。随后以 SeaBIOS 启动 raw，采集 serial 与 8s / 25s / 55s 截图。</p>
              {run?.verdict && (
                <div className={run.verdict.pass ? "pass" : "fail"}>{run.verdict.message}</div>
              )}
              <div className="shots">
                {(run?.artifact.screenshots || []).map((s) => (
                  <figure key={s}>
                    <img src={screenshotURL(run!.id, s)} alt={s} />
                    <figcaption>{s.split("/").pop()}</figcaption>
                  </figure>
                ))}
              </div>
            </section>
          )}

          {viewStep === 6 && (
            <section>
              <h2>步骤 6 — 结果与 Glance 上传命令</h2>
              {!run?.ready && <div className="fail">仅当 QEMU 验证 PASS 后才会启用最终命令。</div>}
              {run?.ready && (
                <>
                  <div className="pass">本地 QEMU SeaBIOS 验证 PASS，可以复制下列命令并由操作员手工执行。</div>
                  <dl className="facts">
                    <div>
                      <dt>raw 文件</dt>
                      <dd>{run.artifact.rawPath}</dd>
                    </div>
                    <div>
                      <dt>virtual / actual size</dt>
                      <dd>
                        {formatBytes(run.artifact.virtualSize)} / {formatBytes(run.artifact.actualSize)}
                      </dd>
                    </div>
                    <div>
                      <dt>MD5</dt>
                      <dd>{run.artifact.md5}</dd>
                    </div>
                    <div>
                      <dt>SHA256</dt>
                      <dd>{run.artifact.sha256}</dd>
                    </div>
                  </dl>
                  {run.glance && (
                    <>
                      <CommandBlock title="加载 OpenStack admin 环境" text={run.glance.loadEnv} />
                      <CommandBlock title="openstack image create" text={run.glance.create} />
                      <p className="muted">{run.glance.protectHint}</p>
                      <CommandBlock title="测试通过后设置 protected" text={run.glance.protect} />
                    </>
                  )}
                </>
              )}
            </section>
          )}

          <div className="actions">
            {canNext && (
              <button disabled={busy} onClick={() => act("next")}>
                下一步
              </button>
            )}
            {canRetry && (
              <button disabled={busy} onClick={() => act("retry")}>
                重试失败步骤
              </button>
            )}
            {canCancel && (
              <button className="danger" disabled={busy} onClick={() => act("cancel")}>
                取消构建
              </button>
            )}
          </div>

          <h3>实时日志 {run ? `· ${run.id}` : ""}</h3>
          <pre className="log" ref={logRef}>
            {currentLog || "等待步骤日志…"}
          </pre>
        </main>
      </div>
    </div>
  );
}

function CommandBlock({ title, text }: { title: string; text: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <div className="cmd">
      <div className="cmd-head">
        <strong>{title}</strong>
        <button
          onClick={async () => {
            await copyText(text);
            setCopied(true);
            setTimeout(() => setCopied(false), 1200);
          }}
        >
          {copied ? "已复制" : "复制"}
        </button>
      </div>
      <pre>{text}</pre>
    </div>
  );
}
