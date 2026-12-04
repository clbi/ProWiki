export const calloutTones = ['info', 'success', 'warning', 'danger'] as const
export type CalloutTone = (typeof calloutTones)[number]
