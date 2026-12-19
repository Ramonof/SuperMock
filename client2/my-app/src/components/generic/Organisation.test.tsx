import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import Organisation from "./Organisation"

const request = vi.hoisted(() => vi.fn())
vi.mock("@/utils/request", () => ({ default: request }))
vi.mock("@/main", () => ({ BASE_URL: "/api/v1" }))
afterEach(() => { cleanup(); request.mockReset() })

function open(admin: boolean) {
  request.mockResolvedValueOnce({ data: { organisation: { id: "uuid", name: "Original" } } })
  render(<QueryClientProvider client={new QueryClient()}><Organisation userId={7} admin={admin} /></QueryClientProvider>)
}

it("shows workspace details to regular members without editing controls", async () => {
  open(false)
  await screen.findByText("Original")
  expect(screen.getByText(/Workspace ID · uuid/)).toBeTruthy()
  expect(screen.queryByRole("button")).toBeNull()
  expect(request).toHaveBeenCalledWith(expect.objectContaining({ url: "/api/v1/organisations/self" }))
})

it("validates renames, preserves edits after a failure and uses the stable ID on retry", async () => {
  open(true)
  const field = await screen.findByLabelText("Workspace name") as HTMLInputElement
  const save = screen.getByRole("button", { name: "Rename workspace" }) as HTMLButtonElement
  for (const value of ["   ", "Original ", "я".repeat(121)]) {
    fireEvent.change(field, { target: { value } })
    expect(save.disabled).toBe(true)
  }
  request.mockRejectedValueOnce(new Error()).mockResolvedValueOnce({ data: { organisation: { id: "uuid", name: "New" } } })
  fireEvent.change(field, { target: { value: "  New  " } })
  fireEvent.click(save)
  await screen.findByRole("alert")
  expect(field.value).toBe("  New  ")
  fireEvent.click(save)
  await screen.findByText("Workspace renamed.")
  await waitFor(() => expect(field.value).toBe("New"))
  expect(request).toHaveBeenLastCalledWith({ method: "PUT", url: "/api/v1/organisations/uuid", data: { organisation: { name: "New" } } })
})
