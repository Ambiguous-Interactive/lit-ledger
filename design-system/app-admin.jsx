// app-admin.jsx — admin console router. Wraps screens in AdminShell.

function AdminApp() {
  const st = useStore();
  const [route, setRoute] = React.useState({ screen: "dashboard" });
  const nav = (screen, arg) => {
    if (screen === "settings") setRoute({ screen, tab: arg || "library" });
    else setRoute({ screen, id: arg });
  };
  const activeNav = route.screen === "book" ? "library" : route.screen;

  let content;
  switch (route.screen) {
    case "dashboard": content = <AdminDashboard nav={nav} />; break;
    case "library": content = <AdminLibrary nav={nav} />; break;
    case "book": content = <AdminBookDetail bookId={route.id} nav={nav} />; break;
    case "contacts": content = <AdminContacts nav={nav} />; break;
    case "loans": content = <AdminLoans nav={nav} />; break;
    case "requests": content = <AdminRequests nav={nav} />; break;
    case "sync": content = <AdminSync nav={nav} />; break;
    case "storage": content = <AdminStorage nav={nav} />; break;
    case "import": content = <AdminImportExport nav={nav} />; break;
    case "observability": content = <AdminObservability nav={nav} />; break;
    case "settings": content = <AdminSettings route={route} nav={nav} />; break;
    default: content = <AdminDashboard nav={nav} />;
  }

  return (
    <AdminShell
      active={activeNav}
      onNav={nav}
      currentUser={USERS[0]}
      headerActions={<Button icon="plus" onClick={() => nav("library")}>add book</Button>}
    >
      {content}
    </AdminShell>
  );
}

Object.assign(window, { AdminApp });
