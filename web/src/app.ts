import { initUnsavedChanges } from "./components/unsaved";
// Initialize shared controls before page-specific editors.
import { initPasswordVisibility } from "./components/password";
import { initManagementTables } from "./components/table-filter";
import { initClickableRows } from "./components/clickable-rows";
import { initUI } from "./components/ui";
import { initReceivers } from "./pages/receivers";
import { initForms } from "./components/forms";
import { initSignalForm } from "./pages/signal-form";
import { initSignalMove } from "./pages/signal-move";
import { initReceiverSecurity } from "./pages/receiver-security";
import { initSecrets } from "./pages/secrets";
import { initSecretInputs } from "./components/secret-input";
import { initDashboard } from "./pages/dashboard";
import { initSchedules } from "./pages/schedule";
import { initSignalDetail } from "./pages/signal-detail";
import { initHistory, initRunElapsed } from "./pages/history";
import { initAPITokens } from "./pages/api-tokens";

initUI();
initPasswordVisibility();
initReceivers();
initForms();
initSignalForm();
initReceiverSecurity();
initSecrets();
initSecretInputs();
initDashboard();
initManagementTables();
initClickableRows();
initSchedules();
initSignalMove();
initAPITokens();
initHistory();
initRunElapsed();
initSignalDetail();

initUnsavedChanges();
