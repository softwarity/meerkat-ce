import { Observable } from 'rxjs';

// Saves that follow one another without a button: one request at a time, and
// when the value moved again while one was on its way, one more with the
// latest - never two crossing each other, where the slower would win and the
// second would be sent with a revision the first has already used.
export class LatestSave {
  private busy = false;
  private again = false;

  // `send` builds the request from what the screen holds when it is CALLED,
  // so the one sent after a wait carries the latest value.
  run(send: () => Observable<unknown> | null): void {
    if (this.busy) {
      this.again = true;
      return;
    }
    const request = send();
    if (!request) return;
    this.busy = true;
    const done = () => {
      this.busy = false;
      if (this.again) {
        this.again = false;
        this.run(send);
      }
    };
    request.subscribe({ next: () => undefined, error: done, complete: done });
  }
}
