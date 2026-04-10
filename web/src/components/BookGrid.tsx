import type { ReactNode } from 'react'

function BookGrid({ children }: { children: ReactNode }) {
  return (
    <div className="grid grid-cols-[repeat(auto-fill,minmax(240px,1fr))] gap-6">
      {children}
    </div>
  )
}

export default BookGrid
