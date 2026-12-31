import { useEffect, useState } from 'react';
import type { BootstrapData, PushEvent } from './api/types';

// Skeleton placeholder page. It only calls getBootstrap and renders the
// connection status plus the project list. Replace with the real App in the
// integration branch (see the note in main.tsx).
export function SkeletonApp() {
  const [data, setData] = useState<BootstrapData | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [events, setEvents] = useState<string[]>([]);

  useEffect(() => {
    const api = window.superiu;
    if (!api) {
      setError('window.superiu 不可用：请通过 Go 桥接服务或本地 fallback 打开页面。');
      return;
    }
    let alive = true;
    const refresh = () => {
      api
        .getBootstrap()
        .then((boot) => {
          if (alive) {
            setData(boot);
            setError(null);
          }
        })
        .catch((err: unknown) => {
          if (alive) setError(err instanceof Error ? err.message : String(err));
        });
    };
    refresh();
    const off = api.onEvent((ev: PushEvent) => {
      setEvents((prev) => {
        const extra =
          ev.type === 'messages'
            ? ` (${ev.messages.length})`
            : ev.type === 'inbox'
              ? ` (${ev.items.length})`
              : '';
        return [`${ev.type}${extra}`, ...prev].slice(0, 10);
      });
      if (ev.type !== 'messages') refresh();
    });
    return () => {
      alive = false;
      off();
    };
  }, []);

  if (error && !data) {
    return (
      <main style={{ fontFamily: 'system-ui, sans-serif', padding: 24 }}>
        <h1>SuperIU WebUI</h1>
        <p style={{ color: '#b91c1c' }}>加载失败：{error}</p>
      </main>
    );
  }
  if (!data) {
    return (
      <main style={{ fontFamily: 'system-ui, sans-serif', padding: 24 }}>
        <h1>SuperIU WebUI</h1>
        <p>正在连接本地桥接服务…</p>
      </main>
    );
  }

  const active = data.projects.find((p) => p.id === data.activeProjectId);
  return (
    <main style={{ fontFamily: 'system-ui, sans-serif', padding: 24, maxWidth: 920, margin: '0 auto' }}>
      <header style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between' }}>
        <h1 style={{ margin: 0 }}>SuperIU WebUI</h1>
        <span
          style={{
            padding: '4px 10px',
            borderRadius: 999,
            fontSize: 13,
            background: data.connection.ok ? '#dcfce7' : '#fee2e2',
            color: data.connection.ok ? '#166534' : '#991b1b',
          }}
        >
          {data.connection.label}
          {data.connection.serverName ? ` · ${data.connection.serverName}` : ''}
        </span>
      </header>

      <section style={{ marginTop: 20 }}>
        <h2 style={{ fontSize: 16 }}>项目（{data.projects.length}）</h2>
        <ul style={{ listStyle: 'none', padding: 0, margin: 0, display: 'grid', gap: 8 }}>
          {data.projects.map((p) => {
            const threads = data.threads.filter((t) => t.projectId === p.id);
            const tasks = data.tasks.filter((t) => t.projectId === p.id);
            return (
              <li
                key={p.id}
                style={{
                  border: p.id === data.activeProjectId ? '2px solid #6366f1' : '1px solid #e5e7eb',
                  borderRadius: 10,
                  padding: '10px 14px',
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                  <span
                    style={{
                      width: 10,
                      height: 10,
                      borderRadius: 999,
                      background: p.color || '#6366f1',
                      display: 'inline-block',
                    }}
                  />
                  <strong>{p.name}</strong>
                  <span style={{ color: '#6b7280', fontSize: 13 }}>{p.path}</span>
                </div>
                <div style={{ color: '#4b5563', fontSize: 13, marginTop: 4 }}>
                  机器：{p.machine || '未知'} · 主对话：{p.leadAgent || '-'} / {p.leadModel || '-'} · 状态：
                  {p.leadStatus || 'idle'} · 线程 {threads.length} · 任务 {tasks.length}
                </div>
              </li>
            );
          })}
        </ul>
      </section>

      <section style={{ marginTop: 20, display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 12 }}>
        <Stat label="线程" value={data.threads.length} />
        <Stat label="任务" value={data.tasks.length} />
        <Stat label="收件箱" value={data.inbox.length} />
      </section>

      <section style={{ marginTop: 20, color: '#374151', fontSize: 14 }}>
        <div>
          当前项目：<strong>{active?.name || '-'}</strong> · 模型选项 {data.models.length} 个
        </div>
        {data.inbox.length > 0 && (
          <div style={{ marginTop: 6 }}>待处理：{data.inbox[0].title}</div>
        )}
      </section>

      <section style={{ marginTop: 20 }}>
        <h2 style={{ fontSize: 16 }}>推送事件</h2>
        {events.length === 0 ? (
          <p style={{ color: '#6b7280', fontSize: 13 }}>暂无事件（操作 remember / sendMessage 等会触发）。</p>
        ) : (
          <ul style={{ fontSize: 13, color: '#374151' }}>
            {events.map((e, i) => (
              <li key={`${e}-${i}`}>{e}</li>
            ))}
          </ul>
        )}
      </section>
    </main>
  );
}

function Stat({ label, value }: { label: string; value: number }) {
  return (
    <div style={{ border: '1px solid #e5e7eb', borderRadius: 10, padding: 12 }}>
      <div style={{ color: '#6b7280', fontSize: 12 }}>{label}</div>
      <div style={{ fontSize: 22, fontWeight: 600 }}>{value}</div>
    </div>
  );
}
