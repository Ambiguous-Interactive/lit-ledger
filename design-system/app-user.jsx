// app-user.jsx — patron web router. Wraps screens in UserShell; reader & audio
// open full-bleed over the app.

function UserApp() {
  const st = useStore();
  const [route, setRoute] = React.useState({ screen: "browse" });
  const nav = (screen, id, extra) => setRoute({ screen, id, extra });

  // immersive full-screen surfaces (no shell)
  if (route.screen === "reader") {
    const back = route.extra?.back || "loans";
    return <Reader bookId={route.id} loanId={route.extra?.loanId} onClose={() => nav(back)} />;
  }
  if (route.screen === "listen") {
    const back = route.extra?.back || "loans";
    return <AudioPlayer bookId={route.id} onClose={() => nav(back)} />;
  }

  const activeNav = ["book", "checkout", "hold", "request"].includes(route.screen) ? "browse"
    : route.screen === "settings" ? null : route.screen;

  let content;
  switch (route.screen) {
    case "browse": content = <UserCatalog nav={nav} />; break;
    case "book": content = <UserBookDetail bookId={route.id} nav={nav} />; break;
    case "checkout": content = <CheckoutFlow bookId={route.id} nav={nav} />; break;
    case "hold": content = <HoldFlow bookId={route.id} nav={nav} />; break;
    case "request": content = <RequestBook nav={nav} />; break;
    case "shelf": content = <UserShelf nav={nav} />; break;
    case "loans": content = <UserLoans nav={nav} initialTab={route.id} />; break;
    case "recs": content = <UserRecommendations nav={nav} />; break;
    case "settings": content = <UserSettings nav={nav} initialTab={route.id} />; break;
    default: content = <UserCatalog nav={nav} />;
  }

  return (
    <UserShell active={activeNav} onNav={nav} currentUser={USERS[2]}>
      {content}
    </UserShell>
  );
}

Object.assign(window, { UserApp });
