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

const auditURL = "/api/v1/organisations/self/audit-destinations"
const destination = { id: "9007199254740994", bucket: "corp.events", roleArn: "arn:aws:iam::123456789012:role/audit" }

it("queues a test once and keeps delivery and test outcomes separate", async () => {
  open(true)
  await screen.findByDisplayValue("Original")
  expect(request).toHaveBeenCalledTimes(1)
  request.mockResolvedValueOnce({ status: 204 })
  fireEvent.click(screen.getByText("Audit events"))
  fireEvent.change(await screen.findByLabelText("Bucket name"), { target: { value: destination.bucket } })
  fireEvent.change(screen.getByLabelText("Role ARN"), { target: { value: destination.roleArn } })
  request.mockResolvedValueOnce({ data: destination })
  fireEvent.click(screen.getByText("Save destination"))
  await screen.findByText("No audit events delivered yet.")
  expect(request).toHaveBeenLastCalledWith({ method: "POST", url: auditURL, data: { bucket: destination.bucket, roleArn: destination.roleArn } })
  const pending = { ...destination, testRequestedAt: "2026-01-01T00:00:00Z" }
  request.mockResolvedValueOnce({ status: 202 }).mockResolvedValueOnce({ data: pending })
  fireEvent.click(screen.getByText("Test destination"))
  await screen.findByText(/Test queued/)
  expect(request).toHaveBeenCalledWith({ method: "POST", url: auditURL + "/" + destination.id + "/test" })
  expect((screen.getByText("Test destination") as HTMLButtonElement).disabled).toBe(true)
  request.mockResolvedValueOnce({ data: { ...pending, testCompletedAt: pending.testRequestedAt,
    lastSuccess: pending.testRequestedAt, lastError: "Upload failed" } })
  fireEvent.click(screen.getByText("Refresh status"))
  await screen.findByText(/Test file delivered/)
  expect(screen.getByText(/Last delivery/)).toBeTruthy()
  expect(screen.getByRole("alert").textContent).toBe("Upload failed")
})

it("requires confirmation and keeps a replacement destination after a stale deletion", async () => {
  open(true)
  request.mockResolvedValueOnce({ data: destination })
  fireEvent.click(screen.getByText("Audit events"))
  const remove = await screen.findByText("Delete destination")
  const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true).mockReturnValueOnce(true)
  fireEvent.click(remove)
  expect(confirm).toHaveBeenCalledOnce()
  expect(request).toHaveBeenCalledTimes(2)
  request.mockRejectedValueOnce({ isAxiosError: true, response: { status: 404 } }).mockResolvedValueOnce({ data: { ...destination, id: "13" } })
  fireEvent.click(remove)
  await screen.findByText(/The destination changed/)
  request.mockResolvedValueOnce({ status: 204 })
  fireEvent.click(screen.getByText("Delete destination"))
  await screen.findByText("Save destination")
  expect(request).toHaveBeenLastCalledWith({ method: "DELETE", url: auditURL + "/13" })
})
