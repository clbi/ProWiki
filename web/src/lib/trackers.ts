import type { TrackerLink } from './api.gen'

export const providerLabel: Record<TrackerLink['provider'], string> = { gitlab: 'GitLab', github: 'GitHub', 'azure-devops': 'Azure DevOps' }
