import { useEffect, useState } from "react";
import { getReport, type ReportData, ApiError } from "../api";
import "./print.css";

export function PrintPage() {
  const name = location.pathname.slice("/print/".length);
  const [report, setReport] = useState<ReportData | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let cancelled = false;
    getReport(name)
      .then((data) => {
        if (!cancelled) setReport(data);
      })
      .catch((failure: unknown) => {
        if (!cancelled) {
          setError(
            failure instanceof ApiError && failure.status === 401
              ? "Please sign in to RallyPilot FMS first."
              : "Unable to load report.",
          );
        }
      });
    return () => {
      cancelled = true;
    };
  }, [name]);

  const landscape = !!report && report.columns.length > 8;
  return (
    <main className={`print-page${landscape ? " landscape" : ""}`}>
      <div className="print-toolbar">
        <button onClick={() => window.print()}>Print</button>
        <button onClick={() => window.close()}>Close</button>
      </div>
      <article className="print-sheet">
        {error ? (
          <p>{error}</p>
        ) : !report ? (
          <p>Loading…</p>
        ) : (
          <>
            <header className="print-heading">
              <img
                src="/api/v1/event/logo/square"
                alt=""
                onError={(event) => {
                  event.currentTarget.style.display = "none";
                }}
              />
              <h1>
                {report.title} – {report.eventName}
              </h1>
            </header>
            <table>
              <thead>
                <tr>
                  {report.columns.map((column, index) => (
                    <th key={index}>{column}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {report.rows.map((row, index) => (
                  <tr key={index}>
                    {row.map((cell, cellIndex) => (
                      <td key={cellIndex}>{cell}</td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
            {report.notes.map((note, index) => (
              <p key={index}>{note}</p>
            ))}
            <footer>Generated {new Date(report.generatedAt).toLocaleString("en-US")} · RallyPilot FMS</footer>
          </>
        )}
      </article>
    </main>
  );
}
