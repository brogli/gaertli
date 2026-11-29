// Requirements: FR-CONF-09, FR-SYNC-04, FR-SYNC-08, FR-SYNC-09, FR-SYNC-13, FR-SYNC-16, FR-UPD-05, FR-UX-01, FR-UX-12, FR-UX-15, FR-UX-16, FR-UX-28
import { flushPromises, mount, type DOMWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, nextTick } from 'vue'

const { Facade } = vi.hoisted(() => ({ Facade: { Jobs: vi.fn() } }))
vi.mock('../../../bindings/github.com/brogli/gaertli/internal/app', () => ({ Facade }))

vi.mock('@wailsio/runtime', () => import('@/testing/runtime'))

import { useJobNotices } from '../useJobNotices'
import { useSyncStore } from '@/stores/sync'
import { useBranchesStore } from '@/stores/branches'
import {
  Code,
  JobKind,
  JobState,
  UpdateOutcome,
  type JobInfo,
} from '../../../bindings/github.com/brogli/gaertli/internal/core'
import { mountNotices } from '@/testing/mountNotices'
import { findButton } from '@/testing/findButton'
import { jobFixture } from '@/testing/fixtures/job'
import { refsFixture } from '@/testing/fixtures/refs'

// setUpstream gives the repo one current branch with an upstream.
function setUpstream(): void {
  useBranchesStore().refs = refsFixture({ upstream: 'origin/main' }, ['origin'])
}

function rejectedPushJob(code: Code): JobInfo {
  return jobFixture({
    kind: JobKind.PushJob,
    state: JobState.JobFailed,
    message: 'Updates were rejected',
    error: { code, message: 'Updates were rejected' },
  })
}

const blockedPullJob = jobFixture({
  kind: JobKind.PullJob,
  state: JobState.JobFailed,
  error: { code: Code.DirtyWorktree, message: 'local changes in the way' },
})
const failedFetchJob = jobFixture({
  state: JobState.JobFailed,
  error: { code: Code.AuthFailed, message: 'Could not sign in to the remote.' },
})
const upToDate = {
  outcome: UpdateOutcome.BranchUpToDate,
  from: 'abc1234full',
  to: 'abc1234full',
  commits: 0,
}

// keptTagsFetchJob is a fetch of remote ('' for all) that ended done,
// keeping local tags the remote has on other commits.
function keptTagsFetchJob(id: string, tags: string[], remote = ''): JobInfo {
  return jobFixture({
    id,
    remote,
    state: JobState.JobDone,
    progress: 100,
    fetchResult: { keptTags: tags },
  })
}

// branchUpdateJob is a branch update of feature that ended up to date.
function branchUpdateJob(overrides: Partial<JobInfo> = {}): JobInfo {
  return jobFixture({
    kind: JobKind.UpdateBranchJob,
    branch: 'feature',
    state: JobState.JobDone,
    progress: 100,
    result: upToDate,
    ...overrides,
  })
}

// Host mounts useJobNotices with recorded actions, as SyncControls.vue
// does: the composable only decides which notice to show, the caller keeps
// the pull-mode/confirm logic behind each action.
const onPull = vi.fn()
const onForcePush = vi.fn()
const onStashPull = vi.fn()
const onRetryJob = vi.fn()
const onPullEnded = vi.fn()

const Host = defineComponent({
  setup() {
    useJobNotices({ onPull, onForcePush, onStashPull, onRetryJob, onPullEnded })
    return () => null
  },
})

// mountWithNotices mounts the notice area and Host, returning the notice area.
async function mountWithNotices(): Promise<DOMWrapper<Element>> {
  const body = await mountNotices()
  mount(Host)
  return body
}

describe('useJobNotices', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    onPull.mockReset()
    onForcePush.mockReset()
    onStashPull.mockReset()
    onRetryJob.mockReset()
    onPullEnded.mockReset()
  })

  it('a non-fast-forward push job shows the reason, and Force push runs its action', async () => {
    const notice = await mountWithNotices()
    setUpstream()

    useSyncStore().upsert(rejectedPushJob(Code.NotFastForward))
    await nextTick()

    expect(notice.text()).toContain('Updates were rejected')
    await findButton(notice, 'Force push')!.trigger('click')
    expect(onForcePush).toHaveBeenCalledTimes(1)
  })

  it('clicking Pull in the rejection notice runs the Pull action', async () => {
    const notice = await mountWithNotices()
    setUpstream()

    useSyncStore().upsert(rejectedPushJob(Code.PushRejected))
    await nextTick()

    await findButton(notice, 'Pull')!.trigger('click')
    expect(onPull).toHaveBeenCalledTimes(1)
  })

  it('a rejected push on a branch without upstream shows the error and no Pull or Force push', async () => {
    const notice = await mountWithNotices()
    useBranchesStore().refs = refsFixture()

    useSyncStore().upsert(rejectedPushJob(Code.NotFastForward))
    await nextTick()

    expect(notice.text()).toContain('Updates were rejected')
    expect(findButton(notice, 'Pull')).toBeUndefined()
    expect(findButton(notice, 'Force push')).toBeUndefined()
  })

  it('a later pull clears the rejection notice', async () => {
    const notice = await mountWithNotices()
    const jobs = useSyncStore()

    jobs.upsert(rejectedPushJob(Code.NotFastForward))
    await nextTick()
    expect(notice.find('.p-toast-message').exists()).toBe(true)

    jobs.upsert(
      jobFixture({ id: 'j2', kind: JobKind.PullJob, state: JobState.JobDone, progress: 100 }),
    )
    await nextTick()

    expect(notice.find('.p-toast-message').exists()).toBe(false)
  })

  it('a pull job failed DIRTY_WORKTREE shows "Stash and pull", running PullWithStash', async () => {
    const notice = await mountWithNotices()

    useSyncStore().upsert(blockedPullJob)
    await nextTick()

    expect(notice.text()).toContain('local changes in the way')
    await findButton(notice, 'Stash and pull')!.trigger('click')
    expect(onStashPull).toHaveBeenCalledTimes(1)
  })

  it('every pull end is passed on; one that stopped on conflicts shows no notice', async () => {
    const notice = await mountWithNotices()
    const conflicted = jobFixture({
      id: 'conflicted',
      kind: JobKind.PullJob,
      state: JobState.JobFailed,
      error: { code: Code.Conflicted, message: 'conflicts' },
    })
    const done = jobFixture({ id: 'done', kind: JobKind.PullJob, state: JobState.JobDone })

    useSyncStore().upsert(conflicted)
    useSyncStore().upsert(done)
    await nextTick()

    expect(onPullEnded.mock.calls.map(([job]) => job.id)).toEqual(['conflicted', 'done'])
    expect(notice.find('.p-toast-message').exists()).toBe(false)
  })

  it('a sync failure not explained elsewhere shows a plain notice', async () => {
    const notice = await mountWithNotices()

    useSyncStore().upsert(failedFetchJob)
    await nextTick()

    expect(notice.text()).toContain('Could not sign in to the remote.')
  })

  it("a sync failure's notice shows git's command and stderr behind a details toggle", async () => {
    const notice = await mountWithNotices()

    useSyncStore().upsert(
      jobFixture({
        state: JobState.JobFailed,
        error: {
          code: Code.AuthFailed,
          message: 'Could not sign in to the remote.',
          gitStderr: 'fatal: could not read Username for the remote',
          command: 'git fetch origin',
        },
      }),
    )
    await nextTick()

    expect(notice.text()).toContain('Could not sign in to the remote.')
    expect(notice.text()).not.toContain('could not read Username')

    await findButton(notice, 'show details')!.trigger('click')

    expect(notice.text()).toContain('could not read Username')
    expect(notice.text()).toContain('git fetch origin')
  })

  it('a failure another notice explains shows no extra notice', async () => {
    const notice = await mountWithNotices()
    const jobs = useSyncStore()

    jobs.upsert(
      jobFixture({
        kind: JobKind.PullJob,
        state: JobState.JobFailed,
        error: { code: Code.Conflicted, message: Code.Conflicted },
      }),
    )
    await nextTick()

    expect(notice.find('.p-toast-message').exists()).toBe(false)
  })

  it('a job failed LOCKED shows "Try again", running onRetryJob with the job', async () => {
    const notice = await mountWithNotices()
    const job = jobFixture({
      state: JobState.JobFailed,
      error: {
        code: Code.Locked,
        message: 'Another program is using the repo (holding index.lock).',
      },
    })

    useSyncStore().upsert(job)
    await nextTick()

    await findButton(notice, 'Try again')!.trigger('click')
    expect(onRetryJob).toHaveBeenCalledTimes(1)
    expect(onRetryJob).toHaveBeenCalledWith(job)
  })

  it('an update-branch job ends updated: notice names the branch, commit count, from and to', async () => {
    const notice = await mountWithNotices()

    useSyncStore().upsert(
      branchUpdateJob({
        result: {
          outcome: UpdateOutcome.BranchUpdated,
          from: 'abc1234full',
          to: 'def5678full',
          commits: 3,
        },
      }),
    )
    await nextTick()

    expect(notice.text()).toContain('Updated feature: 3 commits, abc1234 → def5678')
  })

  it('an update-branch job ends up to date: notice says so', async () => {
    const notice = await mountWithNotices()

    useSyncStore().upsert(branchUpdateJob())
    await nextTick()

    expect(notice.text()).toContain('feature is up to date')
  })

  it('an update-branch job fails: notice shows the failure', async () => {
    const notice = await mountWithNotices()

    useSyncStore().upsert(
      branchUpdateJob({
        state: JobState.JobFailed,
        progress: 0,
        error: { code: Code.GitFailed, message: 'could not update' },
      }),
    )
    await nextTick()

    expect(notice.text()).toContain('could not update')
  })

  it('a fetch that kept local tags the remote moved names them', async () => {
    const notice = await mountWithNotices()

    useSyncStore().upsert(keptTagsFetchJob('j1', ['v1', 'v2']))
    await nextTick()

    expect(notice.text()).toContain('Kept your tags v1, v2')
  })

  it('a later fetch keeping the same tags shows no new notice; one keeping others does', async () => {
    const notice = await mountWithNotices()
    const jobs = useSyncStore()
    jobs.upsert(keptTagsFetchJob('j1', ['v1']))
    await flushPromises()
    await notice.get('.p-toast-close-button').trigger('click')
    await flushPromises()

    jobs.upsert(keptTagsFetchJob('j2', ['v1']))
    await flushPromises()
    expect(notice.find('.p-toast-message').exists()).toBe(false)

    jobs.upsert(keptTagsFetchJob('j3', ['v1', 'v2']))
    await flushPromises()
    expect(notice.text()).toContain('Kept your tags v1, v2')
  })

  it('a fetch keeping no tags lets the next one keeping tags show them again', async () => {
    const notice = await mountWithNotices()
    const jobs = useSyncStore()
    jobs.upsert(keptTagsFetchJob('j1', ['v1']))
    await flushPromises()
    await notice.get('.p-toast-close-button').trigger('click')
    jobs.upsert(jobFixture({ id: 'j2', state: JobState.JobDone, progress: 100 }))
    await flushPromises()

    jobs.upsert(keptTagsFetchJob('j3', ['v1']))
    await flushPromises()

    expect(notice.text()).toContain('Kept your tag v1')
  })

  it('a fetch of one remote keeping no tags does not make fetching all name the same tags again', async () => {
    const notice = await mountWithNotices()
    const jobs = useSyncStore()
    jobs.upsert(keptTagsFetchJob('j1', ['v1']))
    await flushPromises()
    await notice.get('.p-toast-close-button').trigger('click')
    jobs.upsert(keptTagsFetchJob('j2', [], 'upstream'))
    await flushPromises()

    jobs.upsert(keptTagsFetchJob('j3', ['v1']))
    await flushPromises()

    expect(notice.find('.p-toast-message').exists()).toBe(false)
  })

  it('a later fetch clears the kept-tags notice', async () => {
    const notice = await mountWithNotices()
    const jobs = useSyncStore()
    jobs.upsert(keptTagsFetchJob('j1', ['v1']))
    await flushPromises()
    expect(notice.text()).toContain('Kept your tag v1')

    jobs.upsert(jobFixture({ id: 'j2', state: JobState.JobDone, progress: 100 }))
    await flushPromises()

    expect(notice.find('.p-toast-message').exists()).toBe(false)
  })

  const endedJobs: [string, JobInfo][] = [
    ['a rejected push', rejectedPushJob(Code.PushRejected)],
    ['a pull blocked by local changes', blockedPullJob],
    ['a failed fetch', failedFetchJob],
    ['a fetch that kept tags', keptTagsFetchJob('j1', ['v1'])],
    ['a branch update', branchUpdateJob()],
  ]

  it.each(endedJobs)(
    '%s: its closed notice does not come back on a later job update or a reload of the jobs',
    async (_, job) => {
      const notice = await mountWithNotices()
      const jobs = useSyncStore()
      jobs.upsert(job)
      await flushPromises()
      await notice.get('.p-toast-close-button').trigger('click')
      await flushPromises()

      jobs.upsert(
        jobFixture({ id: 'j2', kind: JobKind.UpdateBranchJob, branch: 'other', progress: 10 }),
      )
      Facade.Jobs.mockResolvedValue([structuredClone(job)])
      await jobs.load('/repo')
      await flushPromises()

      expect(notice.find('.p-toast-message').exists()).toBe(false)
    },
  )

  it('a job that ended before the window listed it shows no notice', async () => {
    const notice = await mountWithNotices()
    Facade.Jobs.mockResolvedValue(endedJobs.map(([, job], i) => ({ ...job, id: `j${i}` })))

    await useSyncStore().load('/repo')
    await flushPromises()

    expect(notice.find('.p-toast-message').exists()).toBe(false)
  })

  it("one branch's update result leaves another branch's open", async () => {
    const notice = await mountWithNotices()
    const jobs = useSyncStore()

    jobs.upsert(branchUpdateJob())
    jobs.upsert(branchUpdateJob({ id: 'j2', branch: 'topic' }))
    await flushPromises()

    expect(notice.text()).toContain('feature is up to date')
    expect(notice.text()).toContain('topic is up to date')
  })
})
