// @vitest-environment jsdom
import { useState } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { Dialog, DialogContent, DialogDescription, DialogTitle, DialogTrigger } from "@/components/ui/dialog";

// Where the focus goes when a dialog closes (components/ui/dialog.tsx).

function Box({ title, open, close, children }: { title: string; open: boolean; close: () => void; children?: React.ReactNode }) {
  return (
    <Dialog open={open} onOpenChange={(next) => !next && close()}>
      <DialogContent>
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription>x</DialogDescription>
        {children}
      </DialogContent>
    </Dialog>
  );
}

const button = (name: string) => screen.getByRole("button", { name });
function press(name: string) {
  button(name).focus();
  fireEvent.click(button(name));
}
const escape = () => fireEvent.keyDown(document.activeElement!, { key: "Escape" });
const focused = (el: () => Element | null) => waitFor(() => expect(document.activeElement).toBe(el()));

afterEach(cleanup);

describe("when a dialog closes the focus goes back", () => {
  it("to the button that opened it, without a trigger of Radix's", async () => {
    function Page() {
      const [open, setOpen] = useState(false);
      return (
        <>
          <button>other</button>
          <button onClick={() => setOpen(true)}>open</button>
          <Box title="One" open={open} close={() => setOpen(false)}>
            <input autoFocus aria-label="field" />
          </Box>
        </>
      );
    }
    render(<Page />);
    press("open");
    await focused(() => screen.getByLabelText("field"));
    escape();
    await focused(() => button("open"));
  });

  it("to Radix's trigger when nothing had the focus", async () => {
    render(
      <Dialog>
        <DialogTrigger>open</DialogTrigger>
        <DialogContent>
          <DialogTitle>One</DialogTitle>
          <DialogDescription>x</DialogDescription>
        </DialogContent>
      </Dialog>,
    );
    fireEvent.click(button("open"));
    await screen.findByRole("dialog");
    escape();
    await focused(() => button("open"));
  });

  it("to where the button was when that is gone, and leaves no stop there", async () => {
    function Page() {
      const [rows, setRows] = useState(["a", "b"]);
      const [asked, setAsked] = useState<string>();
      return (
        <div data-testid="list">
          {rows.map((r) => (
            <p key={r}>
              <button onClick={() => setAsked(r)}>delete {r}</button>
            </p>
          ))}
          <Box title="Sure?" open={asked !== undefined} close={() => setAsked(undefined)}>
            <button
              onClick={() => {
                setRows(rows.filter((r) => r !== asked));
                setAsked(undefined);
              }}
            >
              yes
            </button>
          </Box>
        </div>
      );
    }
    render(<Page />);
    press("delete a");
    await screen.findByRole("dialog");
    press("yes");
    const list = screen.getByTestId("list");
    await focused(() => list);
    expect(list.tabIndex).toBe(-1);
    button("delete b").focus();
    expect(list.hasAttribute("tabindex")).toBe(false);
  });

  it("past a dialog that opened another one as it closed", async () => {
    function Page() {
      const [step, setStep] = useState(0);
      return (
        <>
          <button onClick={() => setStep(1)}>start</button>
          <Box title="Key" open={step === 1} close={() => setStep(0)}>
            <button onClick={() => setStep(2)}>next</button>
          </Box>
          <Box title="Reason" open={step === 2} close={() => setStep(0)} />
        </>
      );
    }
    render(<Page />);
    press("start");
    await screen.findByRole("dialog", { name: "Key" });
    press("next");
    const second = await screen.findByRole("dialog", { name: "Reason" });
    await waitFor(() => expect(second.contains(document.activeElement)).toBe(true));
    escape();
    await focused(() => button("start"));
  });

  it("into the dialog under it, and not away from where the page has put it", async () => {
    function Page() {
      const [open, setOpen] = useState(0);
      return (
        <>
          <button onClick={() => setOpen(1)}>start</button>
          <input aria-label="elsewhere" />
          <Box title="Outer" open={open > 0} close={() => setOpen(0)}>
            <button onClick={() => setOpen(2)}>more</button>
            <Box title="Inner" open={open === 2} close={() => setOpen(1)} />
          </Box>
        </>
      );
    }
    render(<Page />);
    press("start");
    await screen.findByRole("dialog", { name: "Outer" });
    press("more");
    await screen.findByRole("dialog", { name: "Inner" });
    escape();
    await focused(() => button("more"));
    escape();
    screen.getByLabelText("elsewhere").focus();
    await new Promise((done) => setTimeout(done, 20));
    expect(document.activeElement).toBe(screen.getByLabelText("elsewhere"));
  });
});
