import { randomUUID } from 'node:crypto'
import { execFileSync } from 'node:child_process'
import { resolve } from 'node:path'
import { expect, test } from '@playwright/test'

test('sign in, verify a resume draft, preview documents, and approve an application', async ({ page, request }) => {
  const password = process.env.JOBPILOT_DEV_PASSWORD
  if (!password) throw new Error('JOBPILOT_DEV_PASSWORD is required for the live browser test.')
  const errors: string[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  await page.goto('/#jobs')
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Ranked jobs' })).toHaveCount(0)
  await page.getByLabel('Username').fill('jobpilot')
  await page.getByLabel('Password').fill(password)
  const session = page.waitForResponse((response) => response.url().endsWith('/api/v1/auth/login'))
  await page.getByRole('button', { name: 'Sign in' }).click()
  const auth = await (await session).json()
  const headers = { Authorization: `Bearer ${auth.access_token}` }

  await page.getByRole('link', { name: 'Candidate profile' }).click()
  await page.getByRole('button', { name: 'New profile' }).click()
  await expect(page.getByText('Draft created.')).toBeVisible()
  const fixture = execFileSync(
    process.env.JOBPILOT_PYTHON || 'python',
    ['-c', 'import sys; from candidate_smoke import fixture_docx; sys.stdout.buffer.write(fixture_docx())'],
    { cwd: resolve('../deploy/docker') },
  )
  await page.getByLabel('PDF or DOCX, up to 5 MiB').setInputFiles({
    name: 'browser-resume.docx', mimeType: 'application/octet-stream', buffer: fixture,
  })
  await page.getByRole('button', { name: 'Replace draft from resume' }).click()
  await expect(page.getByText('Resume imported into the draft.')).toBeVisible()
  await expect(page.getByLabel('Full name')).toHaveValue('Test Operator')
  await page.getByLabel('Full name').fill(`Browser Candidate ${randomUUID().slice(0, 6)}`)
  await page.getByLabel('Target roles, one per line').fill('Backend Development')
  await page.getByRole('button', { name: 'Save draft', exact: true }).click()
  await expect(page.getByText('Draft saved.')).toBeVisible()
  const verified = page.waitForResponse((response) => response.url().endsWith('/verify'))
  await page.getByRole('button', { name: 'Save & Verify' }).click()
  const profile = await (await verified).json()
  expect(profile.version_number).toBe(1)
  await page.getByRole('button', { name: /Version 1/ }).click()
  await expect(page.getByLabel('Verified version 1')).toBeVisible()

  const jobsResponse = await request.get('/api/v1/jobs', { headers })
  expect(jobsResponse.ok()).toBeTruthy()
  const jobs = await jobsResponse.json() as { id: string; title: string; status: string }[]
  const opening = jobs.find((job) => job.title === 'Backend Engineer Internship' && job.status === 'analyzed')
  expect(opening, 'Run the Go full-stack integration suite before the browser suite').toBeTruthy()
  const rescored = await request.post(`/api/v1/jobs/${opening!.id}/matches/${profile.candidate_id}/rescore`, { headers })
  expect(rescored.ok()).toBeTruthy()
  await page.getByRole('link', { name: 'Ranked jobs' }).click()
  await page.getByLabel('Eligibility').selectOption('true')
  await page.getByRole('button', { name: /Backend Engineer Internship/ }).first().click()
  await expect(page.getByRole('heading', { name: /Match score/ })).toBeVisible()
  await page.getByRole('button', { name: 'Generate resume' }).click()

  await expect(page.getByRole('heading', { name: 'Resume Studio' })).toBeVisible()
  await expect(page.getByTitle('Resume PDF preview')).toBeVisible({ timeout: 30_000 })
  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Download PDF' }).click()
  expect((await download).suggestedFilename()).toBe('JobPilot-resume.pdf')
  await page.getByRole('button', { name: 'Approve resume' }).click()
  await expect(page.getByText('Approved', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Create application draft' }).click()

  await expect(page.getByRole('heading', { name: 'Application tracker' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Mark as submitted' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Approve application' }).click()
  await expect(page.getByText('Draft → Approved')).toBeVisible()
  await page.getByRole('button', { name: 'Mark as submitted' }).click()
  await expect(page.getByText('Approved → Submitted')).toBeVisible()
  await page.getByLabel('Notes').fill('Browser test submission record')
  await page.getByRole('button', { name: 'Save notes' }).click()
  await expect(page.getByText('Notes updated', { exact: true })).toBeVisible()

  await page.getByRole('link', { name: 'Notifications' }).click()
  await expect(page.getByText(/Resume ready: Backend Engineer Internship/).first()).toBeVisible()
  await page.getByRole('button', { name: 'Mark read' }).first().click()
  await page.getByLabel('Minimum match score').fill('72')
  await page.getByRole('button', { name: 'Save preferences' }).click()
  await expect(page.getByText('Notification preferences saved.')).toBeVisible()
  await page.getByRole('link', { name: 'Operations' }).click()
  await expect(page.getByRole('heading', { name: 'Workflow queue' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Source health' })).toBeVisible()

  await page.getByRole('link', { name: 'Usage' }).click()
  await expect(page.getByRole('heading', { name: 'Model token totals' })).toBeVisible()
  const importUsage = page.getByRole('row').filter({ hasText: 'Resume import' }).first()
  await expect(importUsage.getByRole('cell', { name: 'fixture-extraction' })).toBeVisible()
  await expect(importUsage.getByRole('cell', { name: '125', exact: true })).toBeVisible()
  const usage = await (await request.get('/api/v1/ops/usage', { headers })).json()
  expect(usage.totals.total_tokens).toBe(usage.totals.requests * 125)
  expect(usage.totals.requests).toBeGreaterThan(0)

  await page.setViewportSize({ width: 390, height: 844 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  await page.getByRole('button', { name: 'Sign out' }).click()
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()
  expect(errors).toEqual([])
})
