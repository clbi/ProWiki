/** A random passphrase of 32 characters (about 184 bits) from an alphabet without look-alikes, in groups of eight. */
export function generatePassphrase(): string {
  const alphabet = 'abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789'
  // Skip bytes above the largest multiple of the alphabet size, so every character is equally likely.
  const limit = 256 - (256 % alphabet.length)
  let out = ''
  while (out.length < 32) {
    for (const b of crypto.getRandomValues(new Uint8Array(48))) {
      if (b < limit && out.length < 32) out += alphabet[b % alphabet.length]
    }
  }
  return out.replace(/(.{8})(?!$)/g, '$1-')
}
