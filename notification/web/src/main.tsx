import React, { useEffect, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import {
  Activity,
  ArrowUpRight,
  Bell,
  CheckCircle2,
  ChevronDown,
  CircleAlert,
  Inbox,
  Moon,
  Package,
  Radio,
  RefreshCw,
  Search,
  Sun,
  TriangleAlert,
  X,
} from 'lucide-react'
import '@fontsource/pretendard/400.css'
import '@fontsource/pretendard/600.css'
import './style.css'

interface Topic {
  name: string
  displayName: string
  description: string
  publisher: string
}
interface Note {
  id: string
  topic: string
  event: string
  title: string
  time: number
  message: string
  priority?: number
  click?: string
  tags?: string[]
}
function severity(m: Note) {
  if (/\[RESOLVED\b|^✅|^배포 성공/i.test(m.title)) return 'ok'
  if ((m.priority ?? 3) >= 4 || /\[FIRING\b|^🚨|^배포 실패/i.test(m.title)) return 'urgent'
  return 'normal'
}
const kinds = {
  urgent: { icon: TriangleAlert, name: '중요' },
  normal: { icon: Bell, name: '일반' },
  ok: { icon: CheckCircle2, name: '정상' },
}
function safeLink(raw?: string) {
  if (!raw) return
  try {
    const url = new URL(raw)
    if (['https:', 'http:'].includes(url.protocol) && !url.username && !url.password) return url
  } catch {
    return
  }
}
const localDate = (t: number) => new Date(t * 1000)
const day = (t: number) =>
  localDate(t).toLocaleDateString('ko-KR', { month: 'long', day: 'numeric', weekday: 'short' })
const time = (t: number) =>
  localDate(t).toLocaleTimeString('ko-KR', {
    hour12: false,
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })

class SessionExpired extends Error {}

async function load<T>(path: string, signal: AbortSignal) {
  const response = await fetch('/api/' + path, { signal, redirect: 'error' })
  if (response.status === 401) throw new SessionExpired('로그인이 만료됐어요. 페이지를 다시 열어 로그인하세요.')
  if (!response.ok) throw Error('알림을 가져오지 못했어요. 서버 연결을 확인하고 새로고침하세요.')
  return {
    data: (await response.json()) as T,
    truncated: response.headers.get('X-History-Truncated') === 'true',
  }
}

function useFeed() {
  const [topics, setTopics] = useState<Topic[]>([])
  const [notes, setNotes] = useState<Note[]>([])
  const [truncated, setTruncated] = useState(false)
  const [error, setError] = useState('')
  const [status, setStatus] = useState('연결 중')
  const [generation, reload] = useState(0)
  useEffect(() => {
    const ctrl = new AbortController()
    const { signal } = ctrl
    let active = true
    let stream: EventSource
    let retry: number | undefined
    let delay = 1000
    let snapshot = 0
    let recent: Note[] | null = null
    setError('')
    setStatus('연결 중')
    async function sync() {
      const seq = ++snapshot
      recent = []
      try {
        const [catalog, history] = await Promise.all([
          load<{ topics: Topic[] }>('topics', signal),
          load<Note[]>('notifications', signal),
        ])
        if (!active || seq !== snapshot) return
        setTopics(catalog.data.topics)
        setTruncated(history.truncated)
        setNotes([...new Map([...(recent ?? []), ...history.data].map((m) => [m.id, m])).values()].slice(0, 1000))
        recent = null
        setError('')
      } catch (e) {
        if (active && seq === snapshot) {
          recent = null
          if (e instanceof SessionExpired) {
            stream.close()
            window.clearTimeout(retry)
            setStatus('로그인 만료')
            active = false
          }
          setError(e instanceof Error ? e.message : '조회 실패')
        }
      }
    }
    function connect() {
      if (!active) return
      stream = new EventSource('/api/stream')
      stream.onmessage = ({ data }) => {
        let m: Note
        try {
          m = JSON.parse(data)
        } catch {
          setError('알림을 읽지 못했어요. 새로고침해서 내역을 확인하세요.')
          return
        }
        if (m?.event === 'open') {
          delay = 1000
          setStatus('실시간 연결')
          void sync()
        } else if (m?.event === 'message') {
          recent?.unshift(m)
          if (recent && recent.length > 1000) recent.pop()
          setNotes((prev) => [m, ...prev.filter((n) => n.id !== m.id)].slice(0, 1000))
        }
      }
      stream.onerror = () => {
        setStatus('연결 끊김')
        if (stream.readyState !== EventSource.CLOSED) {
          if (!snapshot) void sync()
          return // 브라우저가 재연결한다.
        }
        // EventSource는 응답 코드를 제공하지 않는다. 같은 인증 경로로 세션을 확인한다.
        void sync().then(() => {
          if (!active) return
          retry = window.setTimeout(connect, delay)
          delay = Math.min(delay * 2, 30000)
        })
      }
    }
    connect()
    return () => {
      active = false
      window.clearTimeout(retry)
      ctrl.abort()
      stream.close()
    }
  }, [generation])
  return { topics, notes, error, status, truncated, refresh: () => reload((v) => v + 1) }
}

function Row({
  item,
  topic,
  expanded,
  toggle,
}: {
  item: Note
  topic?: Topic
  expanded: boolean
  toggle: () => void
}) {
  const kind = severity(item)
  const Icon = kinds[kind].icon
  const url = safeLink(item.click)
  return (
    <article className={expanded ? 'expanded' : ''}>
      <button className="row" onClick={toggle} aria-expanded={expanded}>
        <Icon size={18} className={kind} aria-label={kinds[kind].name} />
        <span className="subject">
          {item.title.replace(/^(🚨|✅)\s*/u, '') || item.message || item.topic}
        </span>
        <span className="source">{topic?.displayName ?? item.topic}</span>
        <time dateTime={localDate(item.time).toISOString()}>{time(item.time)}</time>
        <ChevronDown className="arrow" size={16} />
      </button>
      {expanded && (
        <div className="details">
          <div className="meta">
            <code>{item.topic}</code>
            <span>우선순위 {item.priority ?? 3}</span>
            <span>{localDate(item.time).toLocaleString('ko-KR')}</span>
          </div>
          <p>{item.message || '본문 없음'}</p>
          {!!item.tags?.length && <p className="meta">{item.tags.join(' · ')}</p>}
          {url && (
            <a href={url.href} target="_blank" rel="noreferrer">
              원본 열기 · {url.host} <ArrowUpRight size={15} />
            </a>
          )}
        </div>
      )}
    </article>
  )
}

function App() {
  const { notes, topics, error, status, truncated, refresh } = useFeed()
  const [filter, select] = useState('')
  const [expanded, expand] = useState('')
  const [search, query] = useState('')
  const [dark, theme] = useState(localStorage.getItem('theme') !== 'light')
  const input = useRef<HTMLInputElement>(null)
  const active = topics.find((t) => t.name === filter)
  const important = notes.filter((m) => severity(m) === 'urgent')
  const list = (
    filter === 'urgent' ? important : filter ? notes.filter((m) => m.topic === filter) : notes
  ).filter((m) =>
    [m.title, m.message, m.topic, ...(m.tags ?? [])]
      .join(' ')
      .toLowerCase()
      .includes(search.trim().toLowerCase()),
  )
  function change(v: string) {
    select(v)
    expand('')
    query('')
  }
  useEffect(() => {
    const handler = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        expand('')
        query('')
        input.current?.blur()
      }
      if (e.key === '/' && !e.ctrlKey && !e.metaKey && !e.altKey && document.activeElement !== input.current) {
        e.preventDefault()
        input.current?.focus()
      }
    }
    window.addEventListener('keydown', handler)
    return () => window.removeEventListener('keydown', handler)
  }, [])
  useEffect(() => {
    localStorage.setItem('theme', dark ? 'dark' : 'light')
  }, [dark])
  const nav = (id: string, name: string, icon: React.ReactNode, count: number) => (
    <button key={id} aria-pressed={filter === id} onClick={() => change(id)}>
      {icon}
      {name}
      <b>{count}</b>
    </button>
  )
  return (
    <div className={dark ? 'shell' : 'shell light'}>
      <header>
        <div className="brand">
          <Radio size={25} />
          VPS <span>알림 센터</span>
        </div>
        <span className={'status ' + (status === '실시간 연결' ? 'online' : '')} role="status">
          {status}
        </span>
        <button className="icon" aria-label="새로고침" onClick={refresh} title="새로고침">
          <RefreshCw size={16} />
        </button>
        <button className="icon" aria-label="테마 전환" onClick={() => theme(!dark)} title="테마 전환">
          {dark ? <Sun size={18} /> : <Moon size={18} />}
        </button>
      </header>
      <div className="frame">
        <aside>
          <nav aria-label="알림 필터">
            {nav('', '전체 알림', <Inbox size={17} />, notes.length)}
            {nav(
              'urgent',
              '중요 알림',
              <TriangleAlert className="urgent" size={17} />,
              important.length,
            )}
            <h2>토픽</h2>
            {topics.map((t) =>
              nav(
                t.name,
                t.displayName,
                t.publisher === 'grafana' ? <Activity size={17} /> : <Package size={17} />,
                notes.filter((n) => n.topic === t.name).length,
              ),
            )}
          </nav>
          <div className="server">
            <code>{location.hostname}</code>
            <span>메시지 보관 기간 7일</span>
          </div>
        </aside>
        <main>
          <div className="heading">
            <h1>
              {active?.displayName ?? (filter === 'urgent' ? '중요 알림' : '전체 알림')}{' '}
              <span>{list.length}</span>
            </h1>
            <div className="search">
              <Search size={17} />
              <input
                ref={input}
                type="search"
                placeholder="제목, 본문, 태그 검색"
                value={search}
                onChange={(e) => query(e.target.value)}
                aria-label="알림 검색"
              />
              {search ? (
                <button type="button" aria-label="검색 지우기" onClick={() => query('')}>
                  <X size={16} />
                </button>
              ) : (
                <kbd>/</kbd>
              )}
            </div>
          </div>
          {truncated && <p className="info">알림이 많아 최근 내역만 표시합니다.</p>}
          {active && (
            <div className="info">
              <code>{active.name}</code> {active.description}
            </div>
          )}
          {error && (
            <div role="alert" className="warn">
              <CircleAlert size={18} />
              {error}
              <button onClick={() => location.reload()}>다시 열기</button>
            </div>
          )}
          {!filter && important.length > 0 && (
            <button className="notice" onClick={() => change('urgent')}>
              <CircleAlert size={18} />
              <strong>중요 알림 {important.length}건</strong>
              <span>장애 · 배포 실패 · 높은 우선순위</span>
              <b>모아 보기</b>
              <ChevronDown size={15} />
            </button>
          )}
          {filter === 'urgent' && (
            <p className="info">
              장애 발생, 배포 실패, 우선순위 4 이상의 기록입니다. 현재 상태는 원본에서 확인하세요.
            </p>
          )}
          {list.map((m, i) => (
            <React.Fragment key={m.id}>
              {(!i || day(list[i - 1].time) !== day(m.time)) && <h2>{day(m.time)}</h2>}
              <Row
                item={m}
                topic={topics.find((t) => t.name === m.topic)}
                expanded={expanded === m.id}
                toggle={() => expand(expanded === m.id ? '' : m.id)}
              />
            </React.Fragment>
          ))}
          {!list.length && !error && (
            <div className="empty">
              <Inbox size={30} />
              {search
                ? '검색 결과가 없습니다'
                : status === '연결 중'
                  ? '알림을 가져오는 중입니다'
                  : '표시할 알림이 없습니다'}
            </div>
          )}
        </main>
      </div>
    </div>
  )
}
createRoot(document.getElementById('root')!).render(<App />)
