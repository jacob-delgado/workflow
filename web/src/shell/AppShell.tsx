import { KeyRound, Lock, Workflow } from 'lucide-react'
import { useEffect, useRef } from 'react'
import { useHealth, useHealthStore } from '@/api/health.ts'
import { useSessionStore } from '@/api/session.ts'
import { useEventStream, useSnapshotStore } from '@/api/snapshot.ts'
import { useRefreshViews } from '@/features/issues/issueApi.ts'
import { KeyboardLayer } from '@/features/keyboard/KeyboardLayer.tsx'
import { CiSettled } from '@/features/review/CiSettled.tsx'
import { HereBadge } from '@/features/repositories/HereBadge.tsx'
import { useFollowSwitch } from '@/features/repositories/useFollowSwitch.ts'
import { useFocusedControlInView } from '@/lib/focus.ts'
import { cn } from '@/lib/utils.ts'
import { CredentialsBanner } from './CredentialsBanner.tsx'
import { LoopTrack } from './LoopTrack.tsx'
import { NavRail } from './NavRail.tsx'
import { SectionPanel } from './SectionPanel.tsx'
import { StreamStatus } from './StreamStatus.tsx'
import { ThemeToggle } from './ThemeToggle.tsx'
import { sectionHeadingId, sectionLabel, sectionMeta } from './sections.ts'
import { useApplyTheme } from './useApplyTheme.ts'
import { useUiStore, type Section } from './uiStore.ts'

export function AppShell() {
  const view = useUiStore((state) => state.view)
  const setView = useUiStore((state) => state.setView)
  const refreshViews = useRefreshViews()
  useEventStream(view, () => {
    // The server has no such view (a restart dropped it from the
    // configuration): go back to its default, and read again what it offers.
    setView(null)
    refreshViews()
  })
  useHealth()
  useApplyTheme()
  useFollowSwitch()
  const health = useHealthStore((state) => state.health)
  const section = useUiStore((state) => state.section)
  const main = useSectionFocus(section)
  useFocusedControlInView(main)
  const service = useSnapshotStore((state) => state.snapshot?.messaging.service)

  // The shell is the window's height and never scrolls: the header and the
  // rail hold still, and the content scrolls beneath the header — or, where a
  // section splits into panes, each pane scrolls on its own. Every link in the
  // chain down to the scrolling part sets min-h-0, or it would grow to its
  // content and scroll the page instead. And a scrolling part that holds text
  // kept for a screen reader (sr-only, drawn out of the flow) is positioned,
  // so that text is placed, scrolled and clipped inside it: placed against the
  // window, it would grow the page. The content never scrolls sideways: a word
  // wider than it — a branch, a path, a title the server sends — breaks where
  // it must rather than widen the content past the window.
  return (
    <div className="flex h-dvh flex-col">
      <a
        href="#main"
        className="sr-only focus-visible:not-sr-only focus-visible:absolute focus-visible:left-4 focus-visible:top-2 focus-visible:z-10 focus-visible:rounded-md focus-visible:bg-card focus-visible:px-3 focus-visible:py-1.5 focus-visible:text-sm focus-visible:ring-2 focus-visible:ring-ring"
      >
        Skip to content
      </a>
      <header className="flex flex-wrap items-center justify-between gap-x-group gap-y-tight border-b border-border px-4 py-2.5">
        <span className="flex items-center gap-2 font-semibold tracking-tight">
          <Workflow aria-hidden className="size-5 text-primary" />
          workflow
          {health ? (
            <span className="text-xs font-normal text-muted-foreground tabular-nums">
              {health.version}
            </span>
          ) : null}
        </span>
        <HereBadge />
        <div className="flex items-center gap-item">
          <ThemeToggle />
          <CiSettled />
          <StreamStatus />
        </div>
      </header>
      <LoopTrack />
      {health?.dry_run ? (
        <p
          role="status"
          className="flex items-center gap-2 border-b border-warning/40 bg-warning-surface px-4 py-2 text-sm"
        >
          <Lock aria-hidden className="size-4 shrink-0 text-warning" />
          <span>
            Read-only: started with <code className="font-mono">--dry-run</code>; every write is
            held back.
          </span>
        </p>
      ) : null}
      <CredentialsBanner />
      <SessionRefused />
      <div className="flex min-h-0 flex-1">
        <NavRail />
        <main
          ref={main}
          id="main"
          tabIndex={-1}
          className="relative flex flex-1 flex-col gap-block overflow-auto scroll-py-block p-block wrap-anywhere focus-visible:outline-none has-data-save-bar:scroll-pb-24"
        >
          <SectionHeading section={section} service={service} />
          <SectionPanel section={section} />
        </main>
      </div>
      <KeyboardLayer />
    </div>
  )
}

// SessionRefused says, once the server has refused the page's session, how to
// open the page with one; until then it draws nothing.
function SessionRefused() {
  const refused = useSessionStore((state) => state.refused)
  if (!refused) {
    return null
  }

  return (
    <p
      role="alert"
      className="flex items-center gap-2 border-b border-destructive/40 bg-destructive-surface px-4 py-2 text-sm"
    >
      <KeyRound aria-hidden className="size-4 shrink-0 text-destructive" />
      <span>
        workflow refused this page: it holds no session of the running server. Open the address{' '}
        <code className="font-mono">workflow --web</code> printed as it started; each run prints a
        new one.
      </span>
    </p>
  )
}

// SectionHeading names the section in its system's hue, beside the icon the
// rail shows for it, so the heading and the rail's active item read as one.
// The icon takes the hue itself rather than inheriting it: under reduced
// motion every property transitions for 0.01ms (web/src/index.css), and an
// inherited color reaches an icon's strokes a frame after the heading's text.
function SectionHeading({ section, service }: { section: Section; service: string | undefined }) {
  const { Icon, hue } = sectionMeta[section]

  return (
    <h1 id={sectionHeadingId} className={cn('flex items-center gap-2 text-2xl', hue)}>
      <Icon aria-hidden className={cn('size-6 shrink-0', hue)} />
      {sectionLabel(section, service)}
    </h1>
  )
}

// useSectionFocus hands focus to the content area whenever the section changes —
// from the nav rail or a work-story stage — so a keyboard or screen reader user
// lands in the section they chose rather than being left in the rail, or on a
// button the change took away. The section opens at its top, rather than as far
// down as the last one was scrolled. The first section is no change: on load,
// focus stays where the browser puts it.
function useSectionFocus(section: Section) {
  const main = useRef<HTMLElement>(null)
  const shown = useRef(section)

  useEffect(() => {
    const content = main.current
    if (shown.current === section || content === null) {
      return
    }

    shown.current = section
    content.scrollTop = 0
    content.focus()
  }, [section])

  return main
}
