import { useState, useEffect, useRef, useContext, useMemo } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useChat } from '../hooks/useChat'
import { AppContext } from '../context/AppContext'
import botIcon from '../assets/chat_bot_icon.svg'
import userIcon from '../assets/chat_user_icon.svg'
import adminIcon from '../assets/chat_admin_icon.svg'
import { useTranslation } from 'react-i18next'
import ReactMarkdown from 'react-markdown'

function formatTime(iso) {
    if (!iso) return ''
    try { return new Date(iso).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) }
    catch { return '' }
}
function senderIcon(sender) {
    if (sender === 'bot') return botIcon
    if (sender === 'admin') return adminIcon
    return userIcon
}

const RAG_FOOTER = /\n\n(?:Source|Fuente):\s*([\s\S]*?)(?:\n\n(?:Go to|Ir a):\s*([\s\S]*))?$/

function stripRagFooter(content = '') {
    const raw = String(content ?? '')
    const clean = raw.trimEnd()
    const match = clean.match(RAG_FOOTER)
    return match ? clean.slice(0, match.index).trim() : raw
}

function parseRag(content = '') {
    const raw = String(content ?? '')
    const clean = raw.trimEnd()
    const match = clean.match(RAG_FOOTER)
    if (!match) return { body: raw, sources: [], links: [] }

    const sources = match[1].split(/;\s*/).filter(Boolean)
    const links = [...(match[2] ?? '').matchAll(/\[([^\]]+)\]\((\/[^)]+)\)/g)]
        .map(([, label, href]) => ({ label, href }))

    return { body: stripRagFooter(raw), sources, links }
}

function ragParts(msg) {
    const structuredSources = msg.metadata?.sources ?? []
    const structuredLinks = msg.metadata?.links ?? []

    if (structuredSources.length > 0 || structuredLinks.length > 0) {
        return {
            body: stripRagFooter(msg.content),
            sources: structuredSources.map((s) => s.label ?? `${s.doc} — ${s.section}`),
            links: structuredLinks.map((l) => ({ label: l.label, href: l.route })),
        }
    }

    if (msg.metadata?.intent === 'rag_answer') {
        return parseRag(msg.content)
    }

    return { body: msg.content, sources: [], links: [] }
}

const ChatWidget = () => {
    const { token } = useContext(AppContext)
    const { t, i18n } = useTranslation()
    const navigate = useNavigate()
    const { messages, status, send, sendOption, isConnected, needsManualRetry, manualRetry } = useChat(token, i18n.language)
    const handoff = useMemo(() => {
        const human = messages.some(m =>
            m.sender === 'admin' ||
            m.event === 'admin_joined' ||
            m.metadata?.intent === 'admin_joined'
        )
        if (human) return 'human'

        const escalated = messages.some(m => m.metadata?.action === 'escalate')
        return escalated ? 'waiting' : null
    }, [messages])
    const [open, setOpen] = useState(false)
    const [input, setInput] = useState('')
    const bottomRef = useRef(null)
    const inputRef = useRef(null)

    useEffect(() => { bottomRef.current?.scrollIntoView({ behavior: 'smooth' }) }, [messages])
    useEffect(() => {
        const handler = (e) => navigate(e.detail.route)
        window.addEventListener('chat:navigate', handler)
        return () => window.removeEventListener('chat:navigate', handler)
    }, [navigate])
    useEffect(() => { if (open) inputRef.current?.focus() }, [open])

    const handleSend = () => { const t = input.trim(); if (!t) return; send(t); setInput('') }
    const handleKeyDown = (e) => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); handleSend() } }
    const handleOption = (value, label) => sendOption(value, label)

    const statusDot = {
        open: 'bg-green-400',
        connecting: 'bg-yellow-400 animate-pulse',
        error: 'bg-red-400',
        closed: 'bg-red-400',
        failed: 'bg-red-400',
        idle: 'bg-slate-300',
    }[status] ?? 'bg-slate-300'

    const unreadCount = messages.length

    return (
        <>
            <button
                onClick={() => setOpen((v) => !v)}
                aria-label="Open chat"
                className="fixed bottom-6 right-6 z-50 w-14 h-14 bg-indigo-500 hover:bg-indigo-600 text-white rounded-full shadow-xl flex items-center justify-center transition-all duration-300 hover:scale-110"
            >
                <svg
                    xmlns="http://www.w3.org/2000/svg"
                    className={`w-6 h-6 transition-all duration-200 ${open ? 'scale-0 absolute' : 'scale-100'}`}
                    fill="none" viewBox="0 0 24 24" stroke="currentColor"
                >
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2}
                        d="M8 12h.01M12 12h.01M16 12h.01M21 12c0 4.418-4.03 8-9 8a9.863 9.863 0 01-4.255-.949L3 20l1.395-3.72C3.512 15.042 3 13.574 3 12c0-4.418 4.03-8 9-8s9 3.582 9 8z"
                    />
                </svg>
                <svg
                    xmlns="http://www.w3.org/2000/svg"
                    className={`w-5 h-5 transition-all duration-200 ${open ? 'scale-100' : 'scale-0 absolute'}`}
                    fill="none" viewBox="0 0 24 24" stroke="currentColor"
                >
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M6 18L18 6M6 6l12 12" />
                </svg>
                {!open && unreadCount > 0 && (
                    <span className="absolute -top-1 -right-1 w-5 h-5 bg-red-500 text-white text-[10px] font-bold rounded-full flex items-center justify-center">
                        {unreadCount > 9 ? '9+' : unreadCount}
                    </span>
                )}
            </button>
            <div
                className={`
                    fixed bottom-24 right-6 z-50 w-90 max-w-[calc(100vw-24px)]
                    bg-white rounded-2xl shadow-2xl border border-slate-200
                    flex flex-col overflow-hidden
                    transition-all duration-300 origin-bottom-right
                    ${open
                        ? 'opacity-100 scale-100 pointer-events-auto'
                        : 'opacity-0 scale-95 pointer-events-none'
                    }
                `}
                style={{ height: '520px' }}
            >
                <div className="flex items-center gap-3 px-4 py-3 bg-indigo-500 text-white shrink-0">
                    <div className="relative">
                        <div className="w-8 h-8 rounded-full bg-white/20 flex items-center justify-center">
                            <img src={botIcon} alt="bot" className="w-4 h-4 invert" />
                        </div>
                        <span className={`absolute -bottom-0.5 -right-0.5 w-2.5 h-2.5 rounded-full border-2 border-indigo-500 ${statusDot}`} />
                    </div>
                    <div className="flex-1 min-w-0">
                        <p className="font-semibold text-sm leading-tight truncate">{t('chat.title')}</p>
                        <p className="text-xs text-indigo-200 capitalize">
                            {handoff === 'human'
                                ? t('chat.humanAgent')
                                : handoff === 'waiting'
                                    ? t('chat.waitingAgent')
                                    : status === 'open' ? t('chat.online') : status}
                        </p>
                    </div>
                    <button
                        onClick={() => setOpen(false)}
                        className="text-indigo-200 hover:text-white transition-colors cursor-pointer shrink-0"
                    >
                        <svg xmlns="http://www.w3.org/2000/svg" className="w-5 h-5" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                            <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M6 18L18 6M6 6l12 12" />
                        </svg>
                    </button>
                </div>
                {handoff === 'waiting' && (
                    <div className="px-4 py-1.5 bg-amber-50 border-b border-amber-100 text-[11px] text-amber-700 shrink-0">
                        {t('chat.waitingAgentBanner')}
                    </div>
                )}
                {needsManualRetry && (
                    <div className="px-4 py-2 bg-red-50 border-b border-red-100 flex items-center justify-between gap-2 shrink-0">
                        <span className="text-xs text-red-600">{t('chat.reconnectFailed')}</span>
                        <button
                            onClick={manualRetry}
                            className="text-xs px-3 py-1.5 bg-red-500 hover:bg-red-600 text-white rounded-full cursor-pointer transition-colors font-medium shrink-0"
                        >
                            {t('chat.retry')}
                        </button>
                    </div>
                )}
                <div className="flex-1 overflow-y-auto px-4 py-3 space-y-4 bg-slate-50">
                    {messages.length === 0 && !isConnected && (
                        <div className="flex items-center justify-center h-full text-slate-400 text-sm text-center px-6">
                            {token ? t('chat.connecting') : t('chat.loginPrompt')}
                        </div>
                    )}
                    {messages.map((msg) => {
                        const isUser = msg.sender === 'user'
                        const isAdmin = msg.sender === 'admin'
                        const { body, sources, links } = ragParts(msg)
                        const isRag = msg.metadata?.intent === 'rag_answer' || sources.length > 0 || links.length > 0
                        return (
                            <div key={msg.id} className={`flex gap-2 ${isUser ? 'flex-row-reverse' : 'flex-row'}`}>
                                <div className={`
                                    w-8 h-8 rounded-full flex items-center justify-center shrink-0 border
                                    ${isUser
                                        ? 'bg-indigo-50 border-indigo-200'
                                        : isAdmin
                                            ? 'bg-emerald-50 border-emerald-200'
                                            : 'bg-white border-slate-200'
                                    }
                                `}>
                                    <img src={senderIcon(msg.sender)} alt={msg.sender} className="w-4 h-4" />
                                </div>
                                <div className={`flex flex-col gap-1.5 max-w-[78%] ${isUser ? 'items-end' : 'items-start'}`}>
                                    {!isUser && (
                                        <div className="flex items-center gap-2 px-1">
                                            <span className="text-[10px] text-slate-400 font-medium uppercase tracking-wide">
                                                {isAdmin ? 'Admin' : 'Bot'}
                                            </span>
                                            {isRag && (
                                                <span className="text-[10px] font-medium text-indigo-500">
                                                    {t('chat.ragBadge')}
                                                </span>
                                            )}
                                        </div>
                                    )}
                                    <div className={`
                                        px-4 py-2.5 text-sm leading-relaxed
                                        ${isUser
                                            ? 'bg-indigo-500 text-white rounded-2xl rounded-tr-md shadow-sm'
                                            : isAdmin
                                                ? 'bg-emerald-50 text-emerald-900 border border-emerald-200 rounded-2xl rounded-tl-md shadow-sm'
                                                : 'bg-white text-slate-700 border border-slate-200 rounded-2xl rounded-tl-md shadow-sm'
                                        }
                                    `}>
                                        <ReactMarkdown
                                            components={{
                                                p: ({ children }) => <p className="mb-1 last:mb-0">{children}</p>,
                                                strong: ({ children }) => (
                                                    <strong className={`font-semibold ${isUser ? 'text-white' : 'text-slate-900'}`}>
                                                        {children}
                                                    </strong>
                                                ),
                                                ul: ({ children }) => <ul className="list-none pl-0 space-y-0.5">{children}</ul>,
                                                li: ({ children }) => (
                                                    <li className="flex items-start gap-1.5">
                                                        <span className="text-indigo-400 mt-0.5 shrink-0">•</span>
                                                        <span>{children}</span>
                                                    </li>
                                                ),
                                                a: ({ href = '', children }) => (
                                                    href.startsWith('/') && !href.startsWith('//')
                                                        ? <Link to={href} className="font-medium text-indigo-600 underline hover:text-indigo-800">{children}</Link>
                                                        : <span>{children}</span>
                                                ),
                                            }}
                                        >
                                            {body}
                                        </ReactMarkdown>
                                    </div>
                                    {isRag && (sources.length > 0 || links.length > 0) && (
                                        <div className="flex flex-wrap gap-1.5 px-1">
                                            {sources.map((src) => (
                                                <span
                                                    key={src}
                                                    title={src}
                                                    className="text-[10px] px-2 py-0.5 rounded-full bg-indigo-50 text-indigo-600 border border-indigo-100 max-w-60 truncate"
                                                >
                                                    {src}
                                                </span>
                                            ))}
                                            {links.map((link) => (
                                                <Link
                                                    key={link.href}
                                                    to={link.href}
                                                    className="text-[10px] px-2 py-0.5 rounded-full bg-white text-indigo-600 border border-indigo-200 hover:bg-indigo-50"
                                                >
                                                    {link.label}
                                                </Link>
                                            ))}
                                        </div>
                                    )}
                                    {msg.options?.length > 0 && (
                                        <div className="flex flex-wrap gap-1.5 mt-0.5">
                                            {msg.options.map((opt, idx) => (
                                                <button
                                                    key={`${msg.id}-${idx}-${opt.value}`}
                                                    onClick={() => handleOption(opt.value, opt.label)}
                                                    className="
                                                        text-xs px-3 py-1.5
                                                        bg-white hover:bg-indigo-500 hover:text-white
                                                        text-indigo-600 border border-indigo-200
                                                        rounded-full cursor-pointer transition-all duration-150
                                                        shadow-sm hover:shadow-md hover:border-indigo-500
                                                        font-medium
                                                    "
                                                >
                                                    {opt.label}
                                                </button>
                                            ))}
                                        </div>
                                    )}
                                    <span className="text-[10px] text-slate-400 px-1">
                                        {formatTime(msg.createdAt)}
                                    </span>
                                </div>
                            </div>
                        )
                    })}
                    <div ref={bottomRef} />
                </div>
                <div className="px-3 py-3 border-t border-slate-100 bg-white flex gap-2 items-end shrink-0">
                    <textarea
                        ref={inputRef}
                        rows={1}
                        value={input}
                        onChange={(e) => setInput(e.target.value)}
                        onKeyDown={handleKeyDown}
                        placeholder={t('chat.placeholder')}
                        disabled={!isConnected && !!token}
                        className="
                            flex-1 resize-none text-sm
                            border border-slate-200 rounded-xl
                            px-3 py-2.5
                            focus:outline-none focus:ring-2 focus:ring-indigo-300 focus:border-indigo-300
                            disabled:opacity-50
                            max-h-28 transition-shadow
                        "
                        style={{ lineHeight: '1.4' }}
                    />
                    <button
                        onClick={handleSend}
                        disabled={!input.trim() || (!isConnected && !!token)}
                        className="
                            w-10 h-10 bg-indigo-500 hover:bg-indigo-600
                            disabled:opacity-40 disabled:cursor-not-allowed
                            text-white rounded-xl flex items-center justify-center
                            cursor-pointer transition-colors shrink-0
                            shadow-sm hover:shadow-md
                        "
                    >
                        <svg xmlns="http://www.w3.org/2000/svg" className="w-4 h-4" viewBox="0 0 24 24" fill="currentColor">
                            <path d="M2.01 21L23 12 2.01 3 2 10l15 2-15 2z" />
                        </svg>
                    </button>
                </div>
                <p className="px-4 pb-2 text-[10px] text-slate-400 text-center leading-snug">
                    {t('chat.disclaimer')}
                </p>
            </div>
        </>
    )
}

export default ChatWidget