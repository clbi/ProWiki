/** Splits "a@x.se, b@y.se; c@z.se" into addresses. */
export function splitAddresses(s: string): string[] {
  return s
    .split(/[,;\s]+/)
    .map((a) => a.trim())
    .filter(Boolean)
}

export function joinAddresses(list: string[]): string {
  return list.join(', ')
}

/** The status a reply moves a ticket to by default: "Waiting on customer"
 * when the workflow has it and the ticket is not there already. */
export function waitingStatus(statuses: string[], current: string): string {
  const s = statuses.find((x) => x.toLowerCase() === 'waiting on customer')
  return s && s !== current ? s : ''
}
