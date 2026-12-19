import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import ContactPreferences from "./ContactPreferences"

const request = vi.hoisted(() => vi.fn())
vi.mock("@/utils/request", () => ({ default: request }))
vi.mock("@/main", () => ({ BASE_URL: "/api/v1" }))
afterEach(() => { cleanup(); request.mockReset() })
const profile = { id: 7, user: "alex", role: "user", emailAddress: "a@example.org", marketingOptIn: false }

function setup() {
  const client = new QueryClient()
  const view = (id: number) => <QueryClientProvider client={client}>
    <ContactPreferences key={id} userId={id} />
  </QueryClientProvider>
  const result = render(view(7))
  return (id: number) => result.rerender(view(id))
}

it("sends only contact preferences and lets the owner opt out and clear the address", async () => {
  request.mockResolvedValueOnce({ data: profile })
  setup()
  const email = await screen.findByLabelText("Contact email") as HTMLInputElement
  const consent = screen.getByRole("checkbox", {name: /marketing emails/})
  expect(email.value).toBe(profile.emailAddress)
  expect(email.required).toBe(false)
  fireEvent.click(consent)
  expect(email.required).toBe(true)
  request.mockResolvedValueOnce({ data: { ...profile, marketingOptIn: true } })
  fireEvent.click(screen.getByRole("button", { name: "Save profile" }))
  await screen.findByText("Profile saved.")
  expect(request).toHaveBeenLastCalledWith({ method: "PUT", url: "/api/v1/users/7",
    data: { user: { emailAddress: profile.emailAddress, marketingOptIn: true, shareDirectoryEmail: false } } })
  fireEvent.click(consent)
  fireEvent.change(email, { target: { value: "" } })
  request.mockResolvedValueOnce({ data: { ...profile, emailAddress: "" } })
  fireEvent.click(screen.getByRole("button", { name: "Save profile" }))
  await screen.findByText("Profile saved.")
  expect(request.mock.calls[2][0].data.user).toEqual({ emailAddress: "", marketingOptIn: false, shareDirectoryEmail: false })
})

it("keeps an unsaved edit on failure and isolates the next signed-in account", async () => {
  request.mockResolvedValueOnce({ data: profile }).mockRejectedValueOnce(new Error())
  const switchAccount = setup()
  const email = await screen.findByLabelText("Contact email") as HTMLInputElement
  fireEvent.change(email, { target: { value: "work@example.org" } })
  fireEvent.click(screen.getByRole("button", { name: "Save profile" }))
  await screen.findByRole("alert")
  expect(email.value).toBe("work@example.org")
  request.mockResolvedValueOnce({ data: { ...profile, id: 8, emailAddress: "" } })
  switchAccount(8)
  expect(screen.queryByDisplayValue("work@example.org")).toBeNull()
  await waitFor(() => expect((screen.getByLabelText("Contact email") as HTMLInputElement).value).toBe(""))
  expect(request.mock.calls[2][0].url).toBe("/api/v1/users/8")
})

it("offers a retry without blank editable fields after a failed load", async () => {
  request.mockRejectedValueOnce(new Error()).mockResolvedValueOnce({ data: profile })
  setup()
  fireEvent.click(await screen.findByText("Retry"))
  await screen.findByDisplayValue(profile.emailAddress)
})

it("requires fresh directory consent after editing a shared address", async () => {
  request.mockResolvedValueOnce({ data: { ...profile, shareDirectoryEmail: true } })
  setup()
  const share = await screen.findByRole("checkbox", { name: /member directory/ }) as HTMLInputElement
  const marketing = screen.getByRole("checkbox", { name: /marketing emails/ }) as HTMLInputElement
  expect(share.checked).toBe(true)
  expect(marketing.checked).toBe(false)
  fireEvent.change(screen.getByLabelText("Contact email"), { target: { value: "other@example.org" } })
  expect(share.checked).toBe(false)
  fireEvent.click(share)
  request.mockResolvedValueOnce({ data: { ...profile, emailAddress: "other@example.org", shareDirectoryEmail: true } })
  fireEvent.click(screen.getByRole("button", { name: "Save profile" }))
  await screen.findByText("Profile saved.")
  expect(request.mock.calls[1][0].data.user).toEqual({
    emailAddress: "other@example.org", marketingOptIn: false, shareDirectoryEmail: true,
  })
})
