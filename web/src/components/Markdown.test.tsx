import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { Markdown } from './Markdown'

describe('Markdown', () => {
  it('renders lists, links and emphasis without HTML injection', () => {
    const { container } = render(<Markdown text={'**Risks**\n\n- [PROD-1](/spaces/PROD/items/PROD-1) is *high*\n- `code`\n\n<img src=x onerror=alert(1)> [bad](javascript:alert(1))'} />)
    expect(screen.getByText('Risks').tagName).toBe('STRONG')
    expect(screen.getByRole('link', { name: 'PROD-1' }).getAttribute('href')).toBe('/spaces/PROD/items/PROD-1')
    expect(container.querySelectorAll('li')).toHaveLength(2)
    expect(container.querySelector('img')).toBeNull()
    expect(screen.queryByRole('link', { name: 'bad' })).toBeNull()
  })
})
