import { render, screen } from '@testing-library/react'
import App from './App'

describe('App', () => {
  it('renders Kubun heading', () => {
    render(<App />)
    expect(screen.getByRole('heading', { name: 'Kubun' })).toBeInTheDocument()
  })
})
