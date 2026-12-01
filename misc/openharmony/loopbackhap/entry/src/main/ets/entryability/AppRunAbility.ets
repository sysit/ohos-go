/*
 * Copyright 2026 The Go Authors. All rights reserved.
 * Use of this source code is governed by a BSD-style
 * license that can be found in the LICENSE file.
 *
 * AppRunAbility: starts the app-domain test runner.
 *
 * Started from the host with:
 *   hdc shell aa start -a AppRunAbility -b com.9bt.ohosloop \
 *       --ps apprunHost 10.0.2.2 --ps apprunPort <port> \
 *       --ps apprunName app.test --ps apprunArgs "<arg0>\n<arg1>..."
 *
 * The ability itself does no I/O: the native module connects back to the host,
 * receives the test binary, and runs it inside this application process (app
 * domain), which is the point of the fixture.
 */
import { UIAbility, Want } from '@kit.AbilityKit';
import { hilog } from '@kit.PerformanceAnalysisKit';
import apprun from 'libapprun.so';

export default class AppRunAbility extends UIAbility {
  onCreate(want: Want): void {
    this.startRun(want);
  }

  // A second `aa start` while the ability is alive arrives as onNewWant, not
  // onCreate. Without this the runner only works for the first run after the
  // app process starts.
  onNewWant(want: Want): void {
    this.startRun(want);
  }

  private startRun(want: Want): void {
    const params = want.parameters ?? {};
    if (String(params['goprobe'] ?? '') === '1') {
      const report = apprun.goprobe();
      const chunk = 700;
      for (let i = 0; i < report.length; i += chunk) {
        hilog.info(0x9b03, 'GoProbe', '%{public}s', report.substring(i, i + chunk));
      }
      hilog.info(0x9b03, 'GoProbe', '=== END len=%{public}d ===', report.length);
      return;
    }
    const host = String(params['apprunHost'] ?? '10.0.2.2');
    const port = Number(params['apprunPort'] ?? 0);
    const name = String(params['apprunName'] ?? 'apprun.test');
    const dest = `${this.context.filesDir}/apprun`;
    const rc = apprun.run(host, port, dest, name);
    hilog.info(0x9b02, 'AppRun', 'rc=%{public}d host=%{public}s port=%{public}d dest=%{public}s name=%{public}s', rc, host, port, dest, name);
  }
}
